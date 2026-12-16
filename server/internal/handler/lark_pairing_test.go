package handler

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/util/secretbox"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func pairingFixture(t *testing.T) (*testutil.Fixture, lark.Installation, *lark.PairingService) {
	t.Helper()
	fx := testutil.New(testPool, testWorkspaceID, testUserID)
	agent := fx.Agent(t, "Pairing bot", fx.Runtime(t, "Pairing runtime"))
	id := fx.Insert(t, "channel_installation", testutil.Cols{
		"workspace_id": testWorkspaceID, "agent_id": agent, "target_type": "agent", "target_id": agent,
		"channel_type": "feishu", "installer_user_id": testUserID, "status": "active",
		"config": `{"app_id":"pairing-test","app_secret_encrypted":"dGVzdA=="}`,
	})
	fx.Cleanup(t, "DELETE FROM feishu_pairing WHERE installation_id=$1", id)
	return fx, lark.Installation{ID: parseUUID(id), WorkspaceID: parseUUID(testWorkspaceID), InstallerUserID: parseUUID(testUserID)}, lark.NewPairingService(testHandler.Queries)
}

func TestFeishuPairingOwnerApprovalAndRevoke(t *testing.T) {
	fx, inst, svc := pairingFixture(t)
	ctx := context.Background()
	h := *testHandler
	h.LarkAPIClient = nil
	request, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil || !request.Notify {
		t.Fatalf("request=%+v err=%v", request, err)
	}
	stranger := fx.User(t, "Other owner", "pairing-stranger@test.local")
	fx.Member(t, testWorkspaceID, stranger, "member")
	approve := func(user, actor, code string, status int) map[string]any {
		t.Helper()
		req := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/lark/pairings/approve", map[string]string{"code": code}), "X-User-ID", user, "X-Actor-Source", actor)
		var out map[string]any
		testutil.Call(t, h.ApproveFeishuPairing, req).Want(status).JSON(&out)
		return out
	}
	approve(stranger, "", request.Code, http.StatusNotFound)
	approve(testUserID, "task_token", request.Code, http.StatusForbidden)
	approve(testUserID, "", "bad", http.StatusBadRequest)
	approve(testUserID, "", strings.ToLower(request.Code), http.StatusOK)
	again := approve(testUserID, "", request.Code, http.StatusOK)
	if again["already_approved"] != true {
		t.Fatalf("duplicate approval=%v", again)
	}
	row, err := testHandler.Queries.GetFeishuPairing(ctx, db.GetFeishuPairingParams{InstallationID: inst.ID, WorkspaceID: inst.WorkspaceID, ChannelUserID: "ou_guest"})
	if err != nil || row.Status != "approved" {
		t.Fatalf("row=%+v err=%v", row, err)
	}
	var bindings int
	fx.QueryRow(t, "SELECT count(*) FROM channel_user_binding WHERE installation_id=$1 AND channel_user_id='ou_guest'", inst.ID).Scan(&bindings)
	if bindings != 0 {
		t.Fatal("pairing created a Multica account binding")
	}

	listReq := testutil.WithHeaders(testutil.JSONRequest(http.MethodGet, "/api/lark/pairings", nil), "X-User-ID", testUserID)
	var listed []db.FeishuPairing
	testutil.Call(t, h.ListFeishuPairings, listReq).Want(http.StatusOK).JSON(&listed)
	found := false
	for _, p := range listed {
		if p.ID == row.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("approved user absent from owner's list")
	}

	revokeReq := testutil.WithHeaders(testutil.WithURLParams(testutil.JSONRequest(http.MethodDelete, "/api/lark/pairings/"+uuidToString(row.ID), nil), "id", uuidToString(row.ID)), "X-User-ID", stranger)
	testutil.Call(t, h.RevokeFeishuPairing, revokeReq).Want(http.StatusNotFound)
	revokeReq.Header.Set("X-User-ID", testUserID)
	testutil.Call(t, h.RevokeFeishuPairing, revokeReq).Want(http.StatusOK)
	approve(testUserID, "", request.Code, http.StatusNotFound)
	row, err = testHandler.Queries.GetFeishuPairing(ctx, db.GetFeishuPairingParams{InstallationID: inst.ID, WorkspaceID: inst.WorkspaceID, ChannelUserID: "ou_guest"})
	if err != nil || row.Status != "revoked" {
		t.Fatalf("revoke row=%+v err=%v", row, err)
	}
}

func TestFeishuPairingRequestLifecycle(t *testing.T) {
	fx, inst, svc := pairingFixture(t)
	ctx := context.Background()
	first, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeGroup)
	if err != nil || !first.Notify {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	duplicate, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeGroup)
	if err != nil || duplicate.Notify {
		t.Fatalf("duplicate=%+v err=%v", duplicate, err)
	}
	private, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil || !private.Notify || private.Code != first.Code {
		t.Fatalf("private followup=%+v err=%v", private, err)
	}
	if err = svc.ReleasePrompt(ctx, private); err != nil {
		t.Fatal(err)
	}
	retried, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil || !retried.Notify || retried.Code != first.Code {
		t.Fatalf("delivery retry=%+v err=%v", retried, err)
	}
	fx.Exec(t, "UPDATE feishu_pairing SET expires_at=now()-interval '1 second' WHERE id=$1", first.ID)
	h := *testHandler
	h.LarkAPIClient = nil
	req := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/lark/pairings/approve", map[string]string{"code": first.Code}), "X-User-ID", testUserID)
	testutil.Call(t, h.ApproveFeishuPairing, req).Want(http.StatusNotFound)
	renewed, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil || !renewed.Notify || renewed.Code == first.Code {
		t.Fatalf("renewed=%+v err=%v", renewed, err)
	}
	newOwner := fx.User(t, "New bot owner", "pairing-new-owner@test.local")
	fx.Member(t, testWorkspaceID, newOwner, "member")
	fx.Exec(t, "UPDATE channel_installation SET installer_user_id=$2 WHERE id=$1", inst.ID, newOwner)
	req = testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/lark/pairings/approve", map[string]string{"code": renewed.Code}), "X-User-ID", newOwner)
	testutil.Call(t, h.ApproveFeishuPairing, req).Want(http.StatusNotFound)
	inst.InstallerUserID = parseUUID(newOwner)
	replaced, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil || !replaced.Notify || replaced.Code == renewed.Code {
		t.Fatalf("new owner request=%+v err=%v", replaced, err)
	}
}

func TestFeishuPairingConcurrentPrompt(t *testing.T) {
	_, inst, svc := pairingFixture(t)
	var wg sync.WaitGroup
	var sends atomic.Int32
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := svc.Request(context.Background(), inst, "ou_concurrent", lark.ChatTypeP2P)
			if err != nil {
				t.Error(err)
				return
			}
			if req.Notify {
				sends.Add(1)
			}
		}()
	}
	wg.Wait()
	if sends.Load() != 1 {
		t.Fatalf("prompt claims=%d", sends.Load())
	}
}

func TestFeishuPairingOwnerMembershipRequired(t *testing.T) {
	fx, inst, svc := pairingFixture(t)
	otherWS := fx.Workspace(t, "Owner membership", "pairing-owner-membership")
	fx.Exec(t, "UPDATE channel_installation SET workspace_id=$2 WHERE id=$1", inst.ID, otherWS)
	inst.WorkspaceID = parseUUID(otherWS)
	if _, err := svc.Request(context.Background(), inst, "ou_guest", lark.ChatTypeP2P); err == nil {
		t.Fatal("nonmember owner allowed a pairing request")
	}
}

func TestFeishuPairingBotReplacementInvalidatesGrant(t *testing.T) {
	fx, inst, svc := pairingFixture(t)
	ctx := context.Background()
	request, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil {
		t.Fatal(err)
	}
	h := *testHandler
	h.LarkAPIClient = nil
	req := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/lark/pairings/approve", map[string]string{"code": request.Code}), "X-User-ID", testUserID)
	testutil.Call(t, h.ApproveFeishuPairing, req).Want(http.StatusOK)
	fx.Exec(t, "UPDATE channel_installation SET config=jsonb_set(config,'{app_id}','\"another-bot\"') WHERE id=$1", inst.ID)
	_, err = testHandler.Queries.GetFeishuPairing(ctx, db.GetFeishuPairingParams{InstallationID: inst.ID, WorkspaceID: inst.WorkspaceID, ChannelUserID: "ou_guest"})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("old application grant remains accessible: %v", err)
	}
	req = testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/lark/pairings/approve", map[string]string{"code": request.Code}), "X-User-ID", testUserID)
	testutil.Call(t, h.ApproveFeishuPairing, req).Want(http.StatusNotFound)
	renewed, err := svc.Request(ctx, inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil || !renewed.Notify || renewed.Code == request.Code {
		t.Fatalf("replacement bot pairing=%+v err=%v", renewed, err)
	}
}

type pairingNotificationClient struct {
	lark.APIClient
	calls []lark.PairingPromptParams
}

func (c *pairingNotificationClient) SendPairingPromptCard(_ context.Context, p lark.PairingPromptParams) error {
	c.calls = append(c.calls, p)
	return nil
}
func TestFeishuPairingApprovalNotifiesRequesterOnce(t *testing.T) {
	fx, inst, svc := pairingFixture(t)
	box, err := secretbox.New(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	fx.Exec(t, "UPDATE channel_installation SET config=jsonb_set(config,'{app_secret_encrypted}',to_jsonb($2::text)) WHERE id=$1", inst.ID, base64.StdEncoding.EncodeToString(sealed))
	h := *testHandler
	h.LarkInstallations, err = lark.NewInstallationService(h.Queries, box)
	if err != nil {
		t.Fatal(err)
	}
	client := &pairingNotificationClient{}
	h.LarkAPIClient = client
	request, err := svc.Request(context.Background(), inst, "ou_guest", lark.ChatTypeP2P)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		req := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/lark/pairings/approve", map[string]string{"code": request.Code}), "X-User-ID", testUserID)
		testutil.Call(t, h.ApproveFeishuPairing, req).Want(http.StatusOK)
	}
	if len(client.calls) != 1 || client.calls[0].OpenID != "ou_guest" || !client.calls[0].Approved || client.calls[0].InstallationID.AppID != "pairing-test" {
		t.Fatalf("confirmation calls=%+v", client.calls)
	}
}

func TestFeishuPairingTaskTokensCannotAdministerAccess(t *testing.T) {
	h := &Handler{}
	for _, handler := range []http.HandlerFunc{h.ListFeishuPairings, h.ApproveFeishuPairing, h.RevokeFeishuPairing} {
		req := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/", nil), "X-User-ID", testUserID, "X-Actor-Source", "task_token")
		testutil.Call(t, handler, req).Want(http.StatusForbidden)
	}
}

func TestFeishuPairingChatRepliesStayInTheirConversation(t *testing.T) {
	fx, inst, _ := pairingFixture(t)
	var agentID string
	fx.QueryRow(t, "SELECT agent_id FROM channel_installation WHERE id=$1", inst.ID).Scan(&agentID)
	session := fx.ChatSession(t, agentID)
	binding, err := testHandler.Queries.CreateChannelChatSessionBinding(context.Background(), db.CreateChannelChatSessionBindingParams{
		ChatSessionID: parseUUID(session), InstallationID: inst.ID, AgentID: parseUUID(agentID),
		ChannelType: "feishu", ChannelChatID: "oc_private:agent:" + agentID, ChatType: "p2p",
		Config: []byte(`{"chat_id":"oc_private"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	fx.Cleanup(t, "DELETE FROM channel_chat_session_binding WHERE id=$1", binding.ID)
	fx.InsertNoID(t, "channel_outbound_message", testutil.Cols{
		"installation_id": inst.ID, "channel_type": "feishu", "channel_message_id": "om_reply",
		"binding_id": binding.ID, "route_revision": binding.RouteRevision, "outbound_kind": "text",
	}, "installation_id=$1", inst.ID)
	for _, tc := range []struct {
		message, chat string
		want          bool
	}{
		{"om_reply", "oc_private", true},
		{"om_reply", "oc_someone_else", false},
		{"om_unknown", "oc_private", false},
	} {
		got, err := testHandler.Queries.IsChannelChatReply(context.Background(), db.IsChannelChatReplyParams{InstallationID: inst.ID, MessageID: tc.message, ChatID: tc.chat})
		if err != nil || got != tc.want {
			t.Fatalf("message=%s chat=%s accepted=%v err=%v", tc.message, tc.chat, got, err)
		}
	}
}

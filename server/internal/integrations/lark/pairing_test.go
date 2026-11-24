package lark

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type pairingIdentityStore struct {
	binding   UserBinding
	pairing   db.FeishuPairing
	members   map[pgtype.UUID]bool
	err       error
	requested db.GetFeishuPairingParams
}

func (s *pairingIdentityStore) GetLarkUserBindingByOpenID(context.Context, GetUserBindingByOpenIDParams) (UserBinding, error) {
	if !s.binding.MulticaUserID.Valid {
		return UserBinding{}, pgx.ErrNoRows
	}
	return s.binding, nil
}
func (s *pairingIdentityStore) GetFeishuPairing(_ context.Context, p db.GetFeishuPairingParams) (db.FeishuPairing, error) {
	s.requested = p
	return s.pairing, s.err
}
func (s *pairingIdentityStore) IsWorkspaceMember(_ context.Context, _ pgtype.UUID, user pgtype.UUID) (bool, error) {
	return s.members[user], nil
}

func TestFeishuPairingIdentity(t *testing.T) {
	owner, member, other := binderUUID(1), binderUUID(2), binderUUID(3)
	inst := engine.ResolvedInstallation{ID: binderUUID(4), WorkspaceID: binderUUID(5), InstallerUserID: owner}
	for _, tc := range []struct {
		name, status               string
		bound, approvedBy          pgtype.UUID
		ownerMember, wantDelegated bool
		wantUser                   pgtype.UUID
		wantErr                    error
	}{
		{"approved external user", "approved", pgtype.UUID{}, owner, true, true, owner, nil},
		{"existing member binding", "", member, pgtype.UUID{}, true, false, member, nil},
		{"bound account outside workspace can pair", "approved", other, owner, true, true, owner, nil},
		{"pending cannot invoke", "pending", pgtype.UUID{}, owner, true, false, pgtype.UUID{}, engine.ErrSenderUnbound},
		{"revoked cannot invoke", "revoked", pgtype.UUID{}, owner, true, false, pgtype.UUID{}, engine.ErrSenderUnbound},
		{"owner changed", "approved", pgtype.UUID{}, other, true, false, pgtype.UUID{}, engine.ErrSenderUnbound},
		{"owner left workspace", "approved", pgtype.UUID{}, owner, false, false, pgtype.UUID{}, engine.ErrSenderNotMember},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &pairingIdentityStore{binding: UserBinding{MulticaUserID: tc.bound}, pairing: db.FeishuPairing{Status: tc.status, OwnerUserID: tc.approvedBy}, members: map[pgtype.UUID]bool{owner: tc.ownerMember, member: true}}
			got, err := (&feishuIdentityResolver{store: s}).ResolveSender(context.Background(), inst, channel.InboundMessage{Source: channel.Source{SenderID: "ou_guest"}})
			if !errors.Is(err, tc.wantErr) || got.UserID != tc.wantUser || got.Delegated != tc.wantDelegated {
				t.Fatalf("identity=%+v err=%v", got, err)
			}
			if !tc.bound.Valid || tc.bound == other {
				if s.requested.InstallationID != inst.ID || s.requested.WorkspaceID != inst.WorkspaceID || s.requested.ChannelUserID != "ou_guest" {
					t.Fatalf("incorrect authorization scope: %+v", s.requested)
				}
			}
		})
	}
}

type admissionQueries struct {
	chatReply   bool
	delivery    db.ChannelDelivery
	deliveryErr error
	thread      db.IssueChatThread
	threadErr   error
}

func (s admissionQueries) IsChannelChatReply(context.Context, db.IsChannelChatReplyParams) (bool, error) {
	return s.chatReply, nil
}

func (s admissionQueries) GetChannelDeliveryRouteByMessageID(context.Context, db.GetChannelDeliveryRouteByMessageIDParams) (db.ChannelDelivery, error) {
	return s.delivery, s.deliveryErr
}
func (s admissionQueries) GetIssueChatThreadByRootMessage(context.Context, db.GetIssueChatThreadByRootMessageParams) (db.IssueChatThread, error) {
	return s.thread, s.threadErr
}

func TestFeishuAdmission(t *testing.T) {
	inst := engine.ResolvedInstallation{ID: binderUUID(1), WorkspaceID: binderUUID(2)}
	group := channel.Source{ChatID: "oc_group", ChatType: channel.ChatTypeGroup}
	for _, tc := range []struct {
		name    string
		message channel.InboundMessage
		q       admissionQueries
		want    bool
	}{
		{name: "normal bot chat reply", message: channel.InboundMessage{Source: group, ReplyTo: &channel.ReplyCtx{MessageID: "om_chat"}}, q: admissionQueries{deliveryErr: pgx.ErrNoRows, chatReply: true}, want: true},
		{name: "ordinary group message", message: channel.InboundMessage{Source: group}},
		{name: "unrelated quote", message: channel.InboundMessage{Source: group, ReplyTo: &channel.ReplyCtx{MessageID: "om_other"}}, q: admissionQueries{deliveryErr: pgx.ErrNoRows, threadErr: pgx.ErrNoRows}},
		{name: "mention", message: channel.InboundMessage{Source: group, AddressedToBot: true}, want: true},
		{name: "exact route command", message: channel.InboundMessage{Source: group, CommandText: "/route --agent planner"}, want: true},
		{name: "route prefix is not command", message: channel.InboundMessage{Source: group, CommandText: "/routefoo"}},
		{name: "private message", message: channel.InboundMessage{Source: channel.Source{ChatType: channel.ChatTypeP2P}}, want: true},
		{name: "bot delivery in this chat", message: channel.InboundMessage{Source: group, ReplyTo: &channel.ReplyCtx{MessageID: "om_bot"}}, q: admissionQueries{delivery: db.ChannelDelivery{WorkspaceID: inst.WorkspaceID, DestinationChatID: textOrNull(group.ChatID)}}, want: true},
		{name: "issue notification without destination chat", message: channel.InboundMessage{Source: group, ReplyTo: &channel.ReplyCtx{MessageID: "om_bot"}}, q: admissionQueries{delivery: db.ChannelDelivery{WorkspaceID: inst.WorkspaceID, RouteType: "issue", IssueID: binderUUID(3)}}, want: true},
		{name: "issue notification with different stored chat", message: channel.InboundMessage{Source: group, ReplyTo: &channel.ReplyCtx{MessageID: "om_bot"}}, q: admissionQueries{delivery: db.ChannelDelivery{WorkspaceID: inst.WorkspaceID, RouteType: "issue", IssueID: binderUUID(3), DestinationChatID: textOrNull("oc_other")}}, want: true},
		{name: "issue notification from other workspace", message: channel.InboundMessage{Source: group, ReplyTo: &channel.ReplyCtx{MessageID: "om_bot"}}, q: admissionQueries{delivery: db.ChannelDelivery{WorkspaceID: binderUUID(4), RouteType: "issue", IssueID: binderUUID(3), DestinationChatID: textOrNull(group.ChatID)}}},
		{name: "delivery from other chat", message: channel.InboundMessage{Source: group, ReplyTo: &channel.ReplyCtx{MessageID: "om_bot"}}, q: admissionQueries{delivery: db.ChannelDelivery{WorkspaceID: inst.WorkspaceID, DestinationChatID: textOrNull("oc_other")}}},
		{name: "bot issue topic", message: channel.InboundMessage{Source: channel.Source{ChatID: group.ChatID, ChatType: group.ChatType, ThreadID: "omt_topic"}, ReplyTo: &channel.ReplyCtx{RootID: "om_root"}}, q: admissionQueries{thread: db.IssueChatThread{ChatID: group.ChatID, IssueID: binderUUID(3)}}, want: true},
		{name: "topic from other chat", message: channel.InboundMessage{Source: channel.Source{ChatID: group.ChatID, ChatType: group.ChatType, ThreadID: "omt_topic"}, ReplyTo: &channel.ReplyCtx{RootID: "om_root"}}, q: admissionQueries{thread: db.IssueChatThread{ChatID: "oc_other", IssueID: binderUUID(3)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := (&feishuAdmission{q: tc.q}).Accept(context.Background(), inst, tc.message)
			if err != nil || got != tc.want {
				t.Fatalf("accepted=%v err=%v", got, err)
			}
		})
	}
}

func TestFeishuPairingCannotSelectArbitraryIssue(t *testing.T) {
	// The refusal occurs before any database access, even with an owner-sponsored identity.
	r := NewRouteResolver(nil)
	result, err := r.ResolveRoute(context.Background(), engine.ResolvedInstallation{}, engine.ResolvedIdentity{Delegated: true}, channel.InboundMessage{CommandText: "/route --issue SECRET-1"})
	if err != nil || !result.Handled || result.IssueID.Valid || result.Message == "" {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestFeishuAdmissionReleasesOnLookupFailure(t *testing.T) {
	lookupErr := errors.New("database unavailable")
	for _, q := range []admissionQueries{
		{deliveryErr: lookupErr},
		{deliveryErr: pgx.ErrNoRows, threadErr: lookupErr},
	} {
		msg := channel.InboundMessage{Source: channel.Source{ChatID: "oc_group", ChatType: channel.ChatTypeGroup, ThreadID: "omt_topic"}, ReplyTo: &channel.ReplyCtx{MessageID: "om_parent", RootID: "om_root"}}
		accepted, err := (&feishuAdmission{q: q}).Accept(context.Background(), engine.ResolvedInstallation{}, msg)
		if accepted || !errors.Is(err, lookupErr) {
			t.Fatalf("accepted=%v err=%v", accepted, err)
		}
	}
}

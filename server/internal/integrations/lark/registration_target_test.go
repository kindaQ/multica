package lark

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	"github.com/multica-ai/multica/server/internal/util/secretbox"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type registrationBotAPI struct{ APIClient }

func (registrationBotAPI) GetBotInfo(context.Context, InstallationCredentials) (BotInfo, error) {
	return BotInfo{OpenID: "ou_registration_bot"}, nil
}

func TestRegistrationAutomaticallyBindsLeaderBotToSquad(t *testing.T) {
	pool := channelScopeTestDB(t)
	for _, tc := range []struct {
		name         string
		squads       int
		archived     bool
		reauthorize  bool
		occupied     bool
		denied       bool
		revokedSquad bool
		explicit     bool
		bindFails    bool
		wantSquad    bool
		wantError    string
	}{
		{name: "leader shares on registration", squads: 1, wantSquad: true},
		{name: "no squad keeps personal Bot"},
		{name: "revoked squad Bot can be rebound", squads: 1, revokedSquad: true, wantSquad: true},
		{name: "explicit squad binding stays supported", squads: 1, explicit: true, wantSquad: true},
		{name: "agent owner cannot manage another users squad", squads: 1, denied: true, wantError: "not allowed to manage"},
		{name: "archived squad keeps personal Bot", squads: 1, archived: true},
		{name: "existing personal Bot keeps its identity", squads: 1, reauthorize: true, wantSquad: true},
		{name: "multiple squads require an explicit target", squads: 2, wantError: "multiple squads"},
		{name: "existing squad Bot is preserved", squads: 1, occupied: true, wantError: "already has a Feishu Bot"},
		{name: "installer failure rolls back association", squads: 1, reauthorize: true, bindFails: true, wantError: "installer failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := testutil.New(pool, "", "")
			user := f.User(t, "owner", uuid.NewString()+"@example.test")
			ws := f.Workspace(t, "automatic sharing", "auto-bot-"+uuid.NewString())
			f.WorkspaceID, f.UserID = ws, user
			role := "owner"
			if tc.denied {
				role = "member"
			}
			f.Member(t, ws, user, role)
			creator := user
			if tc.denied {
				creator = f.User(t, "squad creator", uuid.NewString()+"@example.test")
			}
			leader := f.Agent(t, "brain", "")
			worker := f.Agent(t, "planner", "")
			var squad string
			for n := 0; n < tc.squads; n++ {
				cols := testutil.Cols{"workspace_id": ws, "name": uuid.NewString(), "leader_id": leader, "creator_id": creator}
				if tc.archived {
					cols["archived_at"] = time.Now()
				}
				squad = f.Insert(t, "squad", cols)
				f.Insert(t, "squad_member", testutil.Cols{"squad_id": squad, "member_type": "agent", "member_id": worker})
			}
			q := db.New(pool)
			store := NewChannelStore(q)
			box, err := secretbox.New(make([]byte, secretbox.KeySize))
			if err != nil {
				t.Fatal(err)
			}
			installs, err := NewInstallationService(q, box)
			if err != nil {
				t.Fatal(err)
			}
			appID := "cli_" + uuid.NewString()
			var previous Installation
			if tc.reauthorize {
				previous, err = installs.Upsert(ctx, InstallationParams{
					WorkspaceID: util.MustParseUUID(ws), AgentID: util.MustParseUUID(leader),
					AppID: appID, AppSecret: "old-secret", BotOpenID: "ou_old", InstallerUserID: util.MustParseUUID(user),
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.occupied || tc.revokedSquad {
				status := "active"
				if tc.revokedSquad {
					status = "revoked"
				}
				f.Insert(t, "channel_installation", testutil.Cols{
					"workspace_id": ws, "target_type": "squad", "target_id": squad, "channel_type": "feishu",
					"installer_user_id": user, "status": status, "config": `{"app_id":"cli_existing_squad"}`,
				})
			}
			f.Cleanup(t, "DELETE FROM channel_installation WHERE workspace_id=$1", ws)
			f.Cleanup(t, "DELETE FROM channel_user_binding WHERE workspace_id=$1", ws)
			var binder InstallerBinder = NewBindingTokenService(q, pool)
			if tc.bindFails {
				binder = &fakeInstallerBinder{err: errors.New("installer failed")}
			}
			svc := newRegistrationServiceForTest(t)
			svc.api, svc.queries, svc.tx, svc.installs, svc.binder = registrationBotAPI{}, store, pool, installs, binder
			sess := plantSession(t, svc, uuid.NewString(), util.MustParseUUID(ws), time.Now().Add(time.Hour))
			sess.agentID, sess.targetID = util.MustParseUUID(leader), util.MustParseUUID(leader)
			sess.targetType, sess.initiatorID = InstallationTargetAgent, util.MustParseUUID(user)
			if tc.explicit {
				sess.targetType, sess.targetID, sess.agentID = InstallationTargetSquad, util.MustParseUUID(squad), pgtype.UUID{}
			}
			svc.finishSuccess(ctx, sess, &PollResult{ClientID: appID, ClientSecret: "new-secret", OpenID: "ou_owner"}, RegionFeishu)
			state, err := svc.GetSession(ctx, util.MustParseUUID(ws), sess.id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantError != "" {
				if state.Status != RegistrationStatusError || !strings.Contains(state.ErrorMessage, tc.wantError) {
					t.Fatalf("registration outcome: %+v", state)
				}
				var created int
				f.QueryRow(t, "SELECT count(*) FROM channel_installation WHERE workspace_id=$1", ws).Scan(&created)
				wantCount := 0
				if tc.reauthorize || tc.occupied {
					wantCount = 1
				}
				if created != wantCount {
					t.Fatalf("failed registration changed installations: got %d, want %d", created, wantCount)
				}
				if tc.reauthorize {
					inst, err := store.GetLarkInstallation(ctx, previous.ID)
					if err != nil || inst.TargetType != "agent" || inst.TargetID != util.MustParseUUID(leader) {
						t.Fatalf("failed registration changed personal binding: %v, %v", inst.TargetType, err)
					}
				}
				return
			}
			if state.Status != RegistrationStatusSuccess {
				t.Fatalf("registration outcome: %+v", state)
			}
			inst, err := store.GetLarkInstallation(ctx, state.InstallationID)
			if err != nil {
				t.Fatal(err)
			}
			wantType, wantID := "agent", util.MustParseUUID(leader)
			if tc.wantSquad {
				wantType, wantID = "squad", util.MustParseUUID(squad)
			}
			if inst.TargetType != wantType || inst.TargetID != wantID {
				t.Fatalf("target = %s/%v", inst.TargetType, inst.TargetID)
			}
			if tc.reauthorize && inst.ID != previous.ID {
				t.Fatal("reauthorization replaced the existing installation")
			}
			bots, err := store.ListActiveLarkInstallationsAccessibleToAgent(ctx, util.MustParseUUID(ws), util.MustParseUUID(worker))
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantSquad && (len(bots) != 1 || bots[0].ID != inst.ID || inst.AgentID != (pgtype.UUID{})) {
				t.Fatal("planner cannot discover the shared Bot immediately after registration")
			}
			if !tc.wantSquad && len(bots) != 0 {
				t.Fatal("personal Bot was shared without an active squad")
			}
		})
	}
}

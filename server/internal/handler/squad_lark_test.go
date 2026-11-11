package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestSquadAutomaticallySharesExistingLeaderBot(t *testing.T) {
	if testPool == nil {
		t.Skip("database not available")
	}
	for _, tc := range []struct {
		name         string
		update       bool
		withoutBot   bool
		occupied     bool
		disconnected bool
		otherSquad   bool
		foreignOwner bool
		memberOwner  bool
		archived     bool
	}{
		{name: "create after personal binding"},
		{name: "change leader", update: true},
		{name: "create without Bot", withoutBot: true},
		{name: "keep existing squad Bot", update: true, occupied: true},
		{name: "respect disconnected squad Bot", update: true, occupied: true, disconnected: true},
		{name: "do not take another squads Bot", otherSquad: true},
		{name: "invocation permission does not share Bot", foreignOwner: true},
		{name: "leader change respects Bot ownership", update: true, foreignOwner: true},
		{name: "member can share own Bot", memberOwner: true},
		{name: "archived squad does not adopt Bot", update: true, archived: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actor := testUserID
			if tc.foreignOwner || tc.memberOwner {
				actor = dbfx.User(t, "squad member", uuid.NewString()+"@multica.test")
				dbfx.Member(t, testWorkspaceID, actor, "member")
			}
			owner := testUserID
			if tc.memberOwner {
				owner = actor
			}
			leader := dbfx.Agent(t, "brain", "", testutil.Cols{"permission_mode": "public_to", "owner_id": owner})
			dbfx.Insert(t, "agent_invocation_target", testutil.Cols{"agent_id": leader, "target_type": "workspace", "target_id": testWorkspaceID})
			store := lark.NewChannelStore(testHandler.Queries)
			bind := func(targetType, targetID, agentID string) string {
				t.Helper()
				params := lark.UpsertInstallationParams{
					WorkspaceID: parseUUID(testWorkspaceID), TargetType: targetType, TargetID: parseUUID(targetID),
					InstallerUserID: parseUUID(testUserID), AppID: "squad-auto-" + targetID,
					AppSecretEncrypted: []byte("test-only"), BotOpenID: "ou_test", Region: "feishu",
				}
				if agentID != "" {
					params.AgentID = parseUUID(agentID)
				}
				inst, err := store.UpsertLarkInstallation(context.Background(), params)
				if err != nil {
					t.Fatal(err)
				}
				dbfx.Cleanup(t, "DELETE FROM channel_installation WHERE id=$1", inst.ID)
				return uuidToString(inst.ID)
			}
			botID := ""
			expectedTarget := leader
			if tc.otherSquad {
				expectedTarget = dbfx.Squad(t, "existing squad", leader)
				botID = bind("squad", expectedTarget, "")
			} else if !tc.withoutBot {
				botID = bind("agent", leader, leader)
			}
			var squad SquadResponse
			if tc.update {
				oldLeader := dbfx.Agent(t, "old leader", "")
				squadID := dbfx.Squad(t, "rotate leader", oldLeader, testutil.Cols{"creator_id": actor})
				if tc.archived {
					dbfx.Exec(t, "UPDATE squad SET archived_at=now() WHERE id=$1", squadID)
				}
				if tc.occupied {
					existingBot := bind("squad", squadID, "")
					if tc.disconnected {
						dbfx.Exec(t, "UPDATE channel_installation SET status='revoked' WHERE id=$1", existingBot)
					}
				}
				testutil.Call(t, testHandler.UpdateSquad, squadScopeReq(actor, "PATCH", "/api/squads", map[string]any{
					"leader_id": leader,
				}, map[string]string{"id": squadID})).Want(http.StatusOK).JSON(&squad)
			} else {
				squad = createSquadAs(t, actor, "automatic Bot sharing", leader)
			}
			if tc.withoutBot {
				return
			}
			shared := !tc.occupied && !tc.otherSquad && !tc.foreignOwner && !tc.archived
			if shared {
				expectedTarget = squad.ID
			}
			inst, err := store.GetLarkInstallation(context.Background(), parseUUID(botID))
			if err != nil || uuidToString(inst.TargetID) != expectedTarget {
				t.Fatalf("installation target = %s, want %s; error=%v", uuidToString(inst.TargetID), expectedTarget, err)
			}
			if shared {
				worker := dbfx.Agent(t, "planner", "")
				dbfx.SquadMember(t, squad.ID, "agent", worker)
				available, err := store.ListActiveLarkInstallationsAccessibleToAgent(context.Background(), parseUUID(testWorkspaceID), parseUUID(worker))
				if err != nil || len(available) != 1 || uuidToString(available[0].ID) != botID {
					t.Fatalf("planner cannot immediately use the shared Bot: %+v, %v", available, err)
				}
			}
		})
	}
}

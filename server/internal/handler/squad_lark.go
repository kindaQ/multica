package handler

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// associateSquadLeaderBot runs in the squad mutation transaction. Invocation
// permission alone does not authorize sharing another user's personal Bot.
func associateSquadLeaderBot(ctx context.Context, qtx *db.Queries, squad db.Squad, member db.Member, leader db.Agent) (pgtype.UUID, error) {
	if squad.ArchivedAt.Valid || !canManageSquad(member, squad) || (!roleAllowed(member.Role, "owner", "admin") && leader.OwnerID != member.UserID) {
		return pgtype.UUID{}, nil
	}
	store := lark.NewChannelStore(qtx)
	installations, err := store.ListLarkInstallationsByWorkspace(ctx, squad.WorkspaceID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	for _, inst := range installations {
		// Keep an existing squad connection, including an explicit disconnection.
		if inst.TargetType == string(lark.InstallationTargetSquad) && inst.TargetID == squad.ID {
			return pgtype.UUID{}, nil
		}
	}
	for _, inst := range installations {
		if inst.TargetType != string(lark.InstallationTargetAgent) || inst.TargetID != leader.ID || inst.Status != string(lark.InstallationActive) {
			continue
		}
		updated, err := store.RetargetLarkInstallationToSquad(ctx, inst.ID, squad.WorkspaceID, squad.ID, leader.ID)
		// Another squad may have claimed the personal Bot concurrently.
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, nil
		}
		if err != nil {
			return pgtype.UUID{}, err
		}
		return updated.ID, nil
	}
	return pgtype.UUID{}, nil
}

func (h *Handler) publishSquadBotAssociation(workspaceID, userID string, installationID pgtype.UUID) {
	if installationID.Valid {
		h.publish(protocol.EventLarkInstallationCreated, workspaceID, "user", userID, map[string]any{"id": uuidToString(installationID)})
	}
}

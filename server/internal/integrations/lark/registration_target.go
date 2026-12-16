package lark

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// Resolve the leader's squad inside the registration transaction so sharing
// is ready when registration succeeds, regardless of which page is open.
func registrationInstallationTarget(ctx context.Context, store *ChannelStore, p UpsertInstallationParams) (UpsertInstallationParams, error) {
	if p.TargetType != string(InstallationTargetAgent) {
		return p, nil
	}
	squads, err := store.ListSquads(ctx, p.WorkspaceID)
	if err != nil {
		return p, err
	}
	var candidates []db.Squad
	for _, squad := range squads {
		if squad.LeaderID == p.AgentID {
			candidates = append(candidates, squad)
		}
	}
	if len(candidates) == 0 {
		return p, nil
	}
	if len(candidates) > 1 {
		return p, errors.New("this agent leads multiple squads; bind the Bot from the intended squad")
	}
	squad, err := store.LockSquadForUpdate(ctx, db.LockSquadForUpdateParams{ID: candidates[0].ID, WorkspaceID: p.WorkspaceID})
	if err != nil {
		return p, err
	}
	if squad.ArchivedAt.Valid || squad.LeaderID != p.AgentID {
		return p, errors.New("the squad leader changed during registration; retry binding")
	}
	member, err := store.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{
		UserID: p.InstallerUserID, WorkspaceID: p.WorkspaceID,
	})
	if err != nil {
		return p, err
	}
	if member.Role != "owner" && member.Role != "admin" && squad.CreatorID != p.InstallerUserID {
		return p, errors.New("not allowed to manage this squad")
	}
	installations, err := store.ListLarkInstallationsByWorkspace(ctx, p.WorkspaceID)
	if err != nil {
		return p, err
	}
	for _, inst := range installations {
		if inst.TargetType == string(InstallationTargetSquad) && inst.TargetID == squad.ID &&
			inst.Status == string(InstallationActive) && inst.AppID != p.AppID {
			return p, errors.New("this squad already has a Feishu Bot; disconnect it before binding another")
		}
	}
	// Preserve the installation and its conversations when an existing personal
	// Bot is reauthorized after its agent becomes a squad leader.
	for _, inst := range installations {
		if inst.TargetType == string(InstallationTargetAgent) && inst.TargetID == p.AgentID &&
			inst.AppID == p.AppID && inst.Status == string(InstallationActive) {
			if _, err := store.RetargetLarkInstallationToSquad(ctx, inst.ID, p.WorkspaceID, squad.ID, p.AgentID); err != nil {
				return p, err
			}
		}
	}
	p.TargetType = string(InstallationTargetSquad)
	p.TargetID = squad.ID
	p.AgentID = pgtype.UUID{}
	return p, nil
}

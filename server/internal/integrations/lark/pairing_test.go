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

func TestFeishuPairingCannotSelectArbitraryIssue(t *testing.T) {
	// The refusal occurs before any database access, even with an owner-sponsored identity.
	r := NewRouteResolver(nil)
	result, err := r.ResolveRoute(context.Background(), engine.ResolvedInstallation{}, engine.ResolvedIdentity{Delegated: true}, channel.InboundMessage{CommandText: "/route --issue SECRET-1"})
	if err != nil || !result.Handled || result.IssueID.Valid || result.Message == "" {
		t.Fatalf("%+v %v", result, err)
	}
}

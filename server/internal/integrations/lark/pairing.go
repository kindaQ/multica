package lark

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// PairingService grants a Feishu identity access to one owner's bot.
// The owner sponsors execution; the requester never needs a Multica account.
type PairingService struct{ q *db.Queries }

func NewPairingService(q *db.Queries) *PairingService { return &PairingService{q: q} }

type PairingRequest struct {
	ID         pgtype.UUID
	Code       string
	PromptedAt pgtype.Timestamptz
	Notify     bool
}

func (s *PairingService) Request(ctx context.Context, inst Installation, sender OpenID, chatType ChatType) (PairingRequest, error) {
	if sender == "" {
		return PairingRequest{}, errors.New("missing Feishu sender")
	}
	var row db.FeishuPairing
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		code, codeErr := pairingCode()
		if codeErr != nil {
			return PairingRequest{}, codeErr
		}
		row, err = s.q.RequestFeishuPairing(ctx, db.RequestFeishuPairingParams{
			InstallationID: inst.ID, WorkspaceID: inst.WorkspaceID, ChannelUserID: string(sender), Code: code,
		})
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			continue
		}
		break
	}
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = s.q.GetFeishuPairing(ctx, db.GetFeishuPairingParams{InstallationID: inst.ID, WorkspaceID: inst.WorkspaceID, ChannelUserID: string(sender)})
	}
	if err != nil {
		return PairingRequest{}, err
	}
	claimed, err := s.q.ClaimFeishuPairingPrompt(ctx, db.ClaimFeishuPairingPromptParams{ID: row.ID, PromptedIn: pgtype.Text{String: string(chatType), Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return PairingRequest{}, nil
	}
	if err != nil {
		return PairingRequest{}, err
	}
	return PairingRequest{ID: claimed.ID, Code: claimed.Code, PromptedAt: claimed.PromptedAt, Notify: true}, nil
}

func (s *PairingService) ReleasePrompt(ctx context.Context, p PairingRequest) error {
	return s.q.ReleaseFeishuPairingPrompt(ctx, db.ReleaseFeishuPairingPromptParams{ID: p.ID, PromptedAt: p.PromptedAt})
}

func pairingCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate pairing code: %w", err)
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}

// sharedSenderContent preserves the external requester when execution is sponsored.
func sharedSenderContent(sender, content string) string {
	return fmt.Sprintf("飞书用户 %s（机器人共享访问）：\n\n%s", sender, content)
}

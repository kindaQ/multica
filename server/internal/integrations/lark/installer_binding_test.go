package lark

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestInstallerBindingReplacesObsoleteIdentity(t *testing.T) {
	pool := channelScopeTestDB(t)
	ctx := context.Background()
	f := testutil.New(pool, "", "")
	user := f.User(t, "installer", uuid.NewString()+"@example.test")
	otherUser := f.User(t, "other", uuid.NewString()+"@example.test")
	ws := f.Workspace(t, "binding regression", "binding-"+uuid.NewString())
	f.Member(t, ws, user, "owner")
	installation := func() string {
		agent := uuid.NewString()
		return f.Insert(t, "channel_installation", testutil.Cols{
			"workspace_id": ws, "agent_id": agent, "target_type": "agent", "target_id": agent,
			"channel_type": "feishu", "installer_user_id": user,
		})
	}
	inst, otherInst := installation(), installation()
	seed := func(installationID, userID, openID string, at time.Time) {
		f.Insert(t, "channel_user_binding", testutil.Cols{
			"workspace_id": ws, "installation_id": installationID, "multica_user_id": userID,
			"channel_type": "feishu", "channel_user_id": openID, "bound_at": at,
		})
	}
	old := time.Now().Add(-time.Hour)
	seed(inst, user, "ou_old", old)
	seed(inst, user, "ou_current", old.Add(time.Minute))
	seed(inst, otherUser, "ou_other", old)
	seed(otherInst, user, "ou_other_installation", old)
	f.Cleanup(t, "DELETE FROM channel_user_binding WHERE installation_id = $1", inst)
	q := db.New(pool)
	lookup := db.GetChannelUserBindingForMulticaUserParams{
		InstallationID: util.MustParseUUID(inst), MulticaUserID: util.MustParseUUID(user),
	}
	current, err := q.GetChannelUserBindingForMulticaUser(ctx, lookup)
	if err != nil || current.ChannelUserID != "ou_current" {
		t.Fatalf("historical rows selected wrong recipient: %q, %v", current.ChannelUserID, err)
	}
	service := NewBindingTokenService(q, pool)
	params := InstallerBindParams{
		WorkspaceID: util.MustParseUUID(ws), InstallationID: util.MustParseUUID(inst),
		MulticaUserID: util.MustParseUUID(user), LarkOpenID: OpenID("ou_reinstalled"),
	}
	count := func(installationID, userID string) int {
		var n int
		f.QueryRow(t, "SELECT count(*) FROM channel_user_binding WHERE installation_id=$1 AND multica_user_id=$2", installationID, userID).Scan(&n)
		return n
	}
	// A failed registration must keep every previous binding.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := service.BindInstallerTx(ctx, NewChannelStore(q.WithTx(tx)), params); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if count(inst, user) != 2 {
		t.Fatal("rollback removed existing bindings")
	}
	// An identity already owned by somebody else must not replace the owner.
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	conflict := params
	conflict.LarkOpenID = OpenID("ou_other")
	if err := service.BindInstallerTx(ctx, NewChannelStore(q.WithTx(tx)), conflict); !errors.Is(err, ErrBindingAlreadyAssigned) {
		t.Fatalf("conflict: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if count(inst, user) != 2 {
		t.Fatal("conflict removed existing bindings")
	}
	// A successful registration replaces this installer's identities only.
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := service.BindInstallerTx(ctx, NewChannelStore(q.WithTx(tx)), params); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if count(inst, user) != 1 || count(inst, otherUser) != 1 || count(otherInst, user) != 1 {
		t.Fatal("binding cleanup crossed its scope")
	}
	current, err = q.GetChannelUserBindingForMulticaUser(ctx, lookup)
	if err != nil || current.ChannelUserID != "ou_reinstalled" {
		t.Fatalf("new recipient: %q, %v", current.ChannelUserID, err)
	}
	_, err = q.GetChannelUserBindingByUserID(ctx, db.GetChannelUserBindingByUserIDParams{InstallationID: lookup.InstallationID, ChannelUserID: "ou_old"})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("obsolete identity still accepted: %v", err)
	}
}

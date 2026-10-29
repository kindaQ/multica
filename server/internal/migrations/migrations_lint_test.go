package migrations

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Production records the full filename stem. These custom migrations were
// deployed before the upstream merge; preserving their names prevents replay.
var deployedCustomMigrationStems = []string{
	"255_channel_message_routing",
	"256_channel_installation_target_index",
	"257_channel_chat_session_agent_index",
	"258_channel_route_context_id_index",
	"259_channel_route_context_primary_key",
	"260_channel_route_context_pending_index",
	"261_channel_route_context_expiry_index",
	"262_channel_delivery_id_index",
	"263_channel_delivery_primary_key",
	"264_channel_delivery_dispatch_index",
	"265_channel_delivery_task_index",
	"266_channel_delivery_message_id_index",
	"267_channel_delivery_message_primary_key",
	"268_channel_delivery_message_idempotency_index",
	"269_channel_delivery_message_platform_index",
	"270_channel_delivery_task_destination_index",
	"271_channel_chat_pending_fresh",
	"272_instance_admin",
	"273_instance_admin_email_index",
	"274_instance_admin_user_index",
	"275_task_message_tool_analytics_index",
	"432_channel_route_context_force_fresh_session",
	"437_task_live_input_pending",
	"438_channel_chat_agent_uidx_drop",
	"439_channel_chat_agent_uidx_partial",
	"440_workspace_default_visible",
	"441_issue_chat_thread",
	"442_issue_chat_thread_index",
	"443_issue_chat_thread_root_message_index",
	"444_channel_delivery_chat_type",
	"445_issue_chat_thread_collapse_duplicate_topics",
	"446_issue_chat_thread_single_topic_index",
}

func TestMigrationNumericPrefixesAreUnique(t *testing.T) {
	files := migrationFilesForLint(t, "*.up.sql")

	// Migrations through 128 contain historical duplicate numeric prefixes.
	// From 129 onward, keep the numeric sequence unique so release tooling and
	// operators can identify one schema change unambiguously by its number.
	const firstUniqueMigrationNumber = 129
	stemByNumber := make(map[int]string)
	deployed := make(map[string]bool, len(deployedCustomMigrationStems))
	for _, stem := range deployedCustomMigrationStems {
		deployed[stem] = false
	}
	for _, file := range files {
		stem, _, ok := splitMigrationFilename(filepath.Base(file))
		if !ok {
			continue
		}
		if _, exists := deployed[stem]; exists {
			deployed[stem] = true
			continue
		}
		prefix, _, ok := strings.Cut(stem, "_")
		if !ok {
			continue
		}
		number, err := strconv.Atoi(prefix)
		if err != nil || number < firstUniqueMigrationNumber {
			continue
		}
		if previous, exists := stemByNumber[number]; exists {
			t.Errorf("migrations %s and %s share numeric prefix %s", previous, stem, prefix)
			continue
		}
		stemByNumber[number] = stem
	}
	for stem, found := range deployed {
		if !found {
			t.Errorf("deployed migration %s must retain its filename", stem)
		}
	}
}

func TestMigrationFilesHaveMatchingDirections(t *testing.T) {
	files := migrationFilesForLint(t, "*.sql")

	directionsByStem := make(map[string]map[string]bool)
	for _, file := range files {
		stem, direction, ok := splitMigrationFilename(filepath.Base(file))
		if !ok {
			continue
		}
		if directionsByStem[stem] == nil {
			directionsByStem[stem] = make(map[string]bool)
		}
		directionsByStem[stem][direction] = true
	}

	for stem, directions := range directionsByStem {
		if !directions["up"] || !directions["down"] {
			t.Errorf("migration %s must have both .up.sql and .down.sql files", stem)
		}
	}
}

func migrationFilesForLint(t *testing.T, pattern string) []string {
	t.Helper()

	dir := realMigrationsDir(t)
	files, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no migration files matched %s in %s", pattern, dir)
	}
	sort.Strings(files)
	return files
}

func realMigrationsDir(t *testing.T) string {
	t.Helper()

	_, self, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve migration lint test path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(self), "..", "..", "migrations"))
}

func splitMigrationFilename(name string) (stem, direction string, ok bool) {
	for _, candidateDirection := range []string{"up", "down"} {
		suffix := fmt.Sprintf(".%s.sql", candidateDirection)
		if strings.HasSuffix(name, suffix) {
			return strings.TrimSuffix(name, suffix), candidateDirection, true
		}
	}
	return "", "", false
}

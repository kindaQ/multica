-- One issue has ONE topic. The index from migration 442 carried chat_id, so
-- the same issue could open a second topic in another member's direct chat and
-- its messages would scatter across conversations.
--
-- Rows the old key allowed are collapsed here: the earliest row keeps the
-- topic (its root message id is the one Feishu still holds), later rows are
-- dropped. The unique index that enforces one topic per issue is built in the
-- next migration, which needs this table to be duplicate-free first.
--
-- id breaks ties: two topics opened in the same millisecond would otherwise
-- both survive the comparison and the unique index could not be built.
DELETE FROM issue_chat_thread AS duplicate
USING issue_chat_thread AS keeper
WHERE keeper.workspace_id = duplicate.workspace_id
  AND keeper.installation_id = duplicate.installation_id
  AND keeper.issue_id = duplicate.issue_id
  AND (keeper.created_at, keeper.id) < (duplicate.created_at, duplicate.id);

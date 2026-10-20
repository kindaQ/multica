-- Migration 577 built this index without a retired_at predicate, so a retired
-- route generation kept occupying its slot and /new could never install the
-- next generation: the insert collided with the row StartSession had just
-- retired in the same transaction. Scope the index to live routes only,
-- matching idx_channel_chat_session_binding_active_route.
CREATE UNIQUE INDEX CONCURRENTLY channel_chat_session_binding_agent_uidx ON channel_chat_session_binding (installation_id, channel_chat_id, agent_id) WHERE retired_at IS NULL;
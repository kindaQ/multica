ALTER TABLE channel_route_context
ADD COLUMN force_fresh_session BOOLEAN NOT NULL DEFAULT FALSE;

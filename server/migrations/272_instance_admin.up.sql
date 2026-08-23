CREATE TABLE instance_admin (
    email TEXT NOT NULL,
    user_id UUID,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'active')),
    granted_by_user_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    activated_at TIMESTAMPTZ,
    CHECK (email = lower(btrim(email)))
);

INSERT INTO instance_admin (email)
VALUES ('multica-admin@lixiang.com');

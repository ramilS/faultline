ALTER TABLE api_tokens
    ADD COLUMN scope text NOT NULL DEFAULT 'read',
    ADD CONSTRAINT api_tokens_scope_check CHECK (scope IN ('read', 'read_write'));

ALTER TABLE api_tokens ALTER COLUMN scope DROP DEFAULT;

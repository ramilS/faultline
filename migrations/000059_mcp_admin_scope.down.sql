DELETE FROM api_tokens WHERE scope = 'admin';
DELETE FROM oauth_codes WHERE scope = 'mcp:admin';
DELETE FROM oauth_grants WHERE scope = 'mcp:admin';

ALTER TABLE api_tokens
    DROP CONSTRAINT api_tokens_scope_check,
    ADD CONSTRAINT api_tokens_scope_check CHECK (scope IN ('read', 'read_write'));

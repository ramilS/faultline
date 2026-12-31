ALTER TABLE users
    ADD COLUMN kind text NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'agent')),
    ADD CONSTRAINT users_agent_check CHECK (kind = 'human' OR (role = 'member' AND password_hash IS NULL));

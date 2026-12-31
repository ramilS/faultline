-- WARNING: this deletes every agent with its tokens. An older version does not
-- know the column and would treat an agent as a member who may write.
-- issues.assignee_id has no ON DELETE clause, so assignments go first.
UPDATE issues SET assignee_id = NULL WHERE assignee_id IN (SELECT id FROM users WHERE kind = 'agent');
DELETE FROM users WHERE kind = 'agent';

ALTER TABLE users
    DROP CONSTRAINT users_agent_check,
    DROP COLUMN kind;

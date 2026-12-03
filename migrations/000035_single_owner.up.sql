CREATE UNIQUE INDEX users_single_active_owner_idx ON users (role)
    WHERE role = 'owner' AND deactivated_at IS NULL;

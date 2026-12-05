-- Telegram interactivity (internal/telegrambot). A channel with
-- telegram_buttons puts Resolve and Ignore buttons under its messages, and
-- Faultline then polls its bot for presses.
ALTER TABLE notification_channels
    ADD COLUMN telegram_buttons boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT notification_channels_buttons_telegram_only CHECK (NOT telegram_buttons OR kind = 'telegram');

-- A Faultline user's Telegram account. A button press is honoured only for a
-- linked account, with the access of the user it is linked to.
CREATE TABLE telegram_links (
    user_id           bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    telegram_user_id  bigint NOT NULL UNIQUE,
    telegram_username text NOT NULL DEFAULT '',
    telegram_name     text NOT NULL DEFAULT '',
    notify_assigned   boolean NOT NULL DEFAULT true,
    linked_at         timestamptz NOT NULL DEFAULT now()
);

-- One pending code per user; only its SHA-256 is stored.
CREATE TABLE telegram_link_codes (
    user_id    bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    code_hash  bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL
);

-- Projects whose new issues and regressions a linked user gets as a DM.
CREATE TABLE telegram_subscriptions (
    user_id    bigint NOT NULL REFERENCES telegram_links(user_id) ON DELETE CASCADE,
    project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, project_id)
);

CREATE INDEX telegram_subscriptions_project_idx ON telegram_subscriptions (project_id);

-- Personal messages owed to linked users, drained like
-- notification_deliveries: next_attempt_at doubles as the claim lease.
CREATE TABLE telegram_direct_messages (
    id              bigserial PRIMARY KEY,
    user_id         bigint NOT NULL REFERENCES telegram_links(user_id) ON DELETE CASCADE,
    issue_id        bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    trigger         text NOT NULL CHECK (trigger IN ('assigned', 'new', 'regression', 'escalation')),
    environment     text NOT NULL DEFAULT '',
    event_id        uuid,
    assigned_by     text NOT NULL DEFAULT '',
    attempts        int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX telegram_direct_messages_due_idx ON telegram_direct_messages (next_attempt_at);

-- getUpdates offset per bot, and the lease that lets one Faultline instance
-- poll it at a time: Telegram ends a second concurrent getUpdates with 409.
CREATE TABLE telegram_bot_polls (
    bot_id        bigint PRIMARY KEY,
    update_offset bigint NOT NULL DEFAULT 0,
    lease_owner   text NOT NULL DEFAULT '',
    lease_until   timestamptz
);

-- The key that signs button callback data. The server writes it once, from
-- crypto/rand, on first start.
CREATE TABLE telegram_callback_key (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    key       bytea NOT NULL CHECK (length(key) = 32)
);

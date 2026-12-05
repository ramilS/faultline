-- Channel types built on the webhook (Slack, Discord, Teams, Google Chat,
-- ntfy, Gotify, Zulip), and the webhook's own body template and headers.
-- headers holds [{"name","value"}] and, like secret, is never returned by the
-- API: a header value is often a credential. settings holds a type's other
-- fields (Zulip's bot email, stream and topic).
ALTER TABLE notification_channels
    DROP CONSTRAINT notification_channels_kind_check,
    ADD CONSTRAINT notification_channels_kind_check CHECK (kind IN (
        'telegram', 'webhook', 'slack', 'discord', 'teams', 'googlechat', 'ntfy', 'gotify', 'zulip'
    )),
    ADD COLUMN body_template text NOT NULL DEFAULT '',
    ADD COLUMN headers jsonb NOT NULL DEFAULT '[]',
    ADD COLUMN settings jsonb NOT NULL DEFAULT '{}',
    ADD CONSTRAINT notification_channels_template_webhook_only CHECK (body_template = '' OR kind = 'webhook'),
    ADD CONSTRAINT notification_channels_headers_webhook_only CHECK (headers = '[]'::jsonb OR kind = 'webhook');

-- Identity providers the owner adds through the API (internal/auth
-- ProviderDirectory). The slug is the value user_identities.provider stores;
-- the provider configured in the environment is not a row here.
CREATE TABLE oidc_providers (
    slug            text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,31}$'),
    display_name    text NOT NULL,
    issuer          text NOT NULL,
    client_id       text NOT NULL,
    client_secret   text NOT NULL,
    scopes          text[] NOT NULL DEFAULT '{}',
    use_userinfo    boolean NOT NULL DEFAULT false,
    email_claim          text NOT NULL DEFAULT '',
    email_verified_claim text NOT NULL DEFAULT '',
    name_claim           text NOT NULL DEFAULT '',
    domain_claim         text NOT NULL DEFAULT '',
    groups_claim         text NOT NULL DEFAULT '',
    allowed_domains text[] NOT NULL DEFAULT '{}',
    allowed_groups  text[] NOT NULL DEFAULT '{}',
    link_by_email   boolean NOT NULL DEFAULT false,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

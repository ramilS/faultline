DELETE FROM user_identities WHERE provider IN (SELECT slug FROM oidc_providers);
DROP TABLE oidc_providers;

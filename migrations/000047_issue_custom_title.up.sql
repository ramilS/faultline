-- A title a user gave the issue. When set it overrides both the computed
-- title and display_title wherever the issue is shown; '' means not renamed.
ALTER TABLE issues ADD COLUMN custom_title text NOT NULL DEFAULT '';

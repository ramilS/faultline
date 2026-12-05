-- "Fix with AI" prompt template (internal/fixprompt). NULL means the built-in default.
ALTER TABLE projects ADD COLUMN fix_prompt_template text;

CREATE TABLE IF NOT EXISTS support_inbox_aliases (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    mailbox_id uuid REFERENCES support_mailboxes(id) ON DELETE CASCADE,
    email text NOT NULL CHECK (email = lower(trim(email)) AND email <> '')
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_support_inbox_alias_email ON support_inbox_aliases(workspace_id, email);
CREATE INDEX IF NOT EXISTS idx_support_inbox_aliases_mailbox_id ON support_inbox_aliases(mailbox_id);

/** Open the workspace alias editor with the inbox and optional address selected. */
export function inboxAliasSettingsHref(slug: string, mailboxId?: string | null, add = false, email = '') {
  const params = new URLSearchParams({ tab: 'aliases', alias_inbox: mailboxId || 'shared' });
  if (add) params.set('add_alias', 'true');
  if (email) params.set('alias_email', email);
  return `/w/${encodeURIComponent(slug)}/settings/inboxes-routing?${params}`;
}

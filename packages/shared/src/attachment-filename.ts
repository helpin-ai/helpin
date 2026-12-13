// The browser ellipsizes the leading part only when the rendered label runs out
// of space. Keep a short revision, final word, or archive suffix with the extension.
export function splitAttachmentFilename(name: string) {
  const dot = name.lastIndexOf('.');
  const extension = dot > 0 && /^[a-z0-9]{1,12}$/i.test(name.slice(dot + 1)) ? name.slice(dot) : '';
  const stem = extension ? name.slice(0, dot) : name;
  const ending = stem.match(/[ ._-](?:v\d+(?:\.\d+)*|[^ ._-]{1,10})$/iu);
  const suffix = ending && ending[0] !== stem && ending[0].length <= 16 ? ending[0] : '';
  return { prefix: stem.slice(0, stem.length - suffix.length), suffix, extension };
}

// The row already identifies the file. Keep the actionable part of a rejection
// visible even when the server includes a long filename in its explanation.
export function attachmentErrorDetail(message: string, name: string) {
  if (name && message.startsWith(name + ' ')) return 'This file' + message.slice(name.length);
  if (message === `the file type of ${name} could not be determined`) return 'The file type could not be determined.';
  return message;
}

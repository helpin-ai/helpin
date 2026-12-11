export type { Conversation } from './types/conversation';
export { widgetEmailCollectionState } from './widget-email-collection';
export { compareMessageOrder } from './message-order';
export type { Message, AiSource, Attachment, LinkPreview, PendingAttachment, SystemEventType, AIReplyKind } from './types/message';
export { SYSTEM_EVENT_TYPES } from './types/message';
export type { Organization } from './types/organization';
export type { User } from './types/user';
export type { Workspace, WorkspaceBranding } from './types/workspace';
export type { WidgetConfig, WidgetQuickOption, HelpSpace, ReplyTimePreset } from './types/widget-config';
export {
  REPLY_TIME_PRESETS,
  REPLY_TIME_CUSTOM_MINUTES_MIN,
  REPLY_TIME_CUSTOM_MINUTES_MAX,
  SPECIAL_NOTICE_MAX_LENGTH,
} from './types/widget-config';
export { formatReplyTimeCopy } from './reply-time';
export { EMOJI_CATEGORIES, EMOJI_SEARCH_INDEX, searchEmojis } from './emoji-data';
export type { EmojiCategory } from './emoji-data';
export { ASK_AGENT_BODY_PATH } from './ask-agent-mark';
export { DEFAULT_PRIVACY_NOTICE_TEXT, getPrivacyPolicyURL } from './widget-privacy';
export * from './help-assistant';
export { attachmentErrorDetail, splitAttachmentFilename } from './attachment-filename';

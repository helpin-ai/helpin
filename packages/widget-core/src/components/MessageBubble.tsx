import { AttachmentFilename } from './AttachmentFilename';
import { FunctionComponent } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { LogoImg } from './LogoImg';
import type { Message, Attachment, WidgetConfig } from '../types';
import { renderMarkdown, sanitizeUrl } from '../utils/markdownRenderer';
import { AskAgentAvatar } from './AskAgentAvatar';
import { ChevronDownIcon, DownloadIcon, FileIcon, ThumbsDownIcon, ThumbsUpIcon } from './icons';

interface MessageBubbleProps {
  message: Message;
  config?: WidgetConfig;
  isFirstInGroup?: boolean;
  onImageClick?: (src: string, alt: string) => void;
  onAnswerFeedback?: (messageId: string, helpful: boolean) => Promise<boolean>;
}

// HEIC/HEIF photos are shown as files: most browsers cannot display them.
function isImageType(type: string): boolean {
  return type.startsWith('image/') && type !== 'image/svg+xml' && type !== 'image/heic' && type !== 'image/heif';
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function ImageAttachments({ attachments, onImageClick }: { attachments: Attachment[]; onImageClick?: (src: string, alt: string) => void }) {
  const images = attachments.filter(a => a.url && isImageType(a.fileType));
  if (images.length === 0) return null;
  return (
    <div className="helpin-message-attachments">
      {images.map((att, i) => (
        <button
          key={att.id || i}
          type="button"
          className="helpin-attachment-image"
          onClick={() => onImageClick?.(att.url!, att.fileName)}
        >
          <img src={att.url} alt={att.fileName} loading="lazy" />
        </button>
      ))}
    </div>
  );
}

function VideoAttachment({ url, name }: { url: string; name: string }) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [url]);
  return failed
    ? <p className="helpin-video-fallback">This video cannot play in your browser. Open or download the file below.</p>
    : <video src={url} controls playsInline preload="metadata" aria-label={name} onError={() => setFailed(true)} />;
}

// A file without a URL (a draft in the reply preview) shows its name, not a link.
function isFileRow(attachment: Attachment): boolean {
  return !attachment.url || !isImageType(attachment.fileType);
}

function FileAttachments({ attachments }: { attachments: Attachment[] }) {
  const files = attachments.filter(isFileRow);
  if (files.length === 0) return null;
  return (
    <div className="helpin-message-attachments">
      {files.map((att, i) => !att.url ? (
        <div key={att.id || i} className="helpin-attachment-file" title={att.fileName}>
          <FileIcon size={16} />
          <span className="helpin-attachment-filename"><AttachmentFilename name={att.fileName} /></span>
          {att.fileSize > 0 && <span className="helpin-attachment-size">{formatFileSize(att.fileSize)}</span>}
        </div>
      ) : (
        <div key={att.id || i} className={att.fileType.startsWith('video/') ? 'helpin-attachment-video' : undefined}>
        {att.fileType.startsWith('video/') && <VideoAttachment url={att.url} name={att.fileName} />}
        <a
          className="helpin-attachment-file"
          href={att.url}
          title={att.fileName}
          download={att.fileName}
          target="_blank"
          rel="noopener noreferrer"
        >
          <span className="helpin-sr-only">Download </span>
          <span className="helpin-attachment-filename"><AttachmentFilename name={att.fileName} /></span>
          <span className="helpin-attachment-size">{formatFileSize(att.fileSize)}</span>
          <DownloadIcon size={16} />
        </a>
        </div>
      ))}
    </div>
  );
}

function formatRelativeTime(dateStr: string): string {
  const now = Date.now();
  const then = new Date(dateStr).getTime();
  const diffMs = now - then;
  const diffMin = Math.floor(diffMs / 60000);

  if (diffMin < 1) return 'Just now';
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHours = Math.floor(diffMin / 60);
  if (diffHours < 24) return `${diffHours}h ago`;
  const d = new Date(dateStr);
  return d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
}

function formatSourceCount(count: number): string {
  return `${count} source${count === 1 ? '' : 's'}`;
}

function linkPreviewHost(preview: NonNullable<Message['linkPreviews']>[number]): string {
  try {
    return new URL(preview.url).hostname.replace(/^www\./, '') || preview.host;
  } catch {
    return preview.host.replace(/^www\./, '');
  }
}

function LinkPreviews({ previews, outgoing }: { previews: NonNullable<Message['linkPreviews']>; outgoing: boolean }) {
  if (previews.length === 0) return null;
  return (
    <div className="helpin-link-previews">
      {previews.map((preview, index) => (
        <a
          key={`${preview.url}-${index}`}
          className={`helpin-link-preview ${outgoing ? 'helpin-link-preview--outgoing' : ''}`}
          href={preview.url}
          target="_blank"
          rel="noopener noreferrer"
        >
          <div className="helpin-link-preview-body">
            <div className="helpin-link-preview-copy">
              <div className="helpin-link-preview-host">
                <span>{preview.site_name || linkPreviewHost(preview)}</span>
                {preview.url.toLowerCase().startsWith('http://') && <span className="helpin-link-preview-security">Not secure</span>}
              </div>
              <div className="helpin-link-preview-title">{preview.title}</div>
            </div>
            <svg className="helpin-link-preview-icon" viewBox="0 0 16 16" aria-hidden="true">
              <path d="M6 3H3.75A.75.75 0 0 0 3 3.75v8.5c0 .414.336.75.75.75h8.5a.75.75 0 0 0 .75-.75V10M9 3h4v4M13 3 7.5 8.5" />
            </svg>
          </div>
        </a>
      ))}
    </div>
  );
}

function MessageContent({ message }: { message: Message }) {
  const [quotedExpanded, setQuotedExpanded] = useState(false);
  const isEmail = message.viaChannel === 'email';
  const visibleContent = isEmail && message.emailVisibleText !== undefined
    ? message.emailVisibleText
    : message.content;
  const quotedContent = message.emailQuotedText?.trim() ?? '';
  const hasQuotedContent = isEmail
    && message.emailHasQuotedContent === true
    && quotedContent.length > 0;

  return (
    <div className={isEmail ? 'helpin-email-message-content' : undefined}>
      {visibleContent.trim().length > 0 && (
        <div
          className="helpin-message-content" dir="auto"
          dangerouslySetInnerHTML={{ __html: renderMarkdown(visibleContent) }}
        />
      )}

      {hasQuotedContent && (
        <div className="helpin-email-history">
          <button
            type="button"
            className="helpin-email-history-toggle"
            aria-expanded={quotedExpanded}
            onClick={() => setQuotedExpanded(previous => !previous)}
          >
            {quotedExpanded ? 'Hide previous messages' : 'Show previous messages'}
          </button>
          {quotedExpanded && (
            <div
              className="helpin-message-content helpin-email-quoted-content"
              dangerouslySetInnerHTML={{ __html: renderMarkdown(quotedContent) }}
            />
          )}
        </div>
      )}
    </div>
  );
}

/** The sources an AI answer used, listed inside its bubble and numbered when there are several. Web links open in a new window. */
function SourceList({ id, sources }: { id: string; sources: NonNullable<Message['sources']> }) {
  const List = sources.length > 1 ? 'ol' : 'ul';
  return (
    <List id={id} className="helpin-sources-list" aria-label="Sources">
      {sources.map((source, idx) => {
        const url = source.url?.trim() || '';
        const href = /^https?:\/\//i.test(url) ? sanitizeUrl(url) : '';
        return (
          <li key={idx}>
            {href ? (
              <a className="helpin-source-item" href={href} target="_blank" rel="noopener noreferrer">
                {source.title}
              </a>
            ) : (
              <span className="helpin-source-item">{source.title}</span>
            )}
          </li>
        );
      })}
    </List>
  );
}

export const MessageBubble: FunctionComponent<MessageBubbleProps> = ({
  message,
  config,
  isFirstInGroup = true,
  onImageClick,
  onAnswerFeedback,
}) => {
  const [savedFeedback, setSavedFeedback] = useState<boolean | undefined>(undefined);
  const [feedbackPending, setFeedbackPending] = useState(false);
  const [feedbackError, setFeedbackError] = useState(false);
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const answerFeedback = message.answerFeedback ?? savedFeedback;
  if (message.isInternal || (message.systemEventType
    && !['teammate_joined', 'delayed_team_reply'].includes(message.systemEventType))) {
    return null;
  }
  const isCustomer = message.role === 'customer';
  const isAI = message.role === 'ai' || (message.role === 'system' && message.senderName === 'Helpin AI');
  const isAgent = message.role === 'agent';
  const isSystem = message.role === 'system';

  const bubbleClass = [
    'helpin-message-bubble',
    isCustomer && 'helpin-message--customer',
    isAgent && 'helpin-message--agent',
    isAI && 'helpin-message--ai',
    isSystem && 'helpin-message--system',
    message.isInternal && 'helpin-message--internal',
    message.isStreaming && 'helpin-message--streaming',
    isCustomer && message.deliveryStatus === 'sending' && 'helpin-message--sending',
  ]
    .filter(Boolean)
    .join(' ');

  const displayContent = message.viaChannel === 'email' && message.emailVisibleText !== undefined
    ? message.emailVisibleText
    : message.content;
  const hasTextContent = displayContent.trim().length > 0;
  const hasFiles = message.attachments?.some(isFileRow) ?? false;
  const hasImages = message.attachments?.some(a => a.url && isImageType(a.fileType)) ?? false;
  const hasSources = Boolean(message.sources && message.sources.length > 0);
  const hasLinkPreviews = Boolean(message.linkPreviews && message.linkPreviews.length > 0);
  const showBubble = hasTextContent || hasFiles || message.viaChannel === 'email' || hasSources || hasLinkPreviews || message.isStreaming;
  const showAnswerFeedback = isAI
    && !message.delayedTeamReply
    && message.id !== '__intro__'
    && hasTextContent
    && !message.isStreaming
    && (Boolean(onAnswerFeedback) || message.answerFeedback !== undefined);
  const hasMeta = hasSources || showAnswerFeedback;
  const sourcesListId = `helpin-sources-${message.id}`;

  const submitAnswerFeedback = async (helpful: boolean) => {
    if (feedbackPending || answerFeedback !== undefined || !onAnswerFeedback) return;
    setFeedbackPending(true);
    setFeedbackError(false);
    try {
      const saved = await onAnswerFeedback(message.id, helpful);
      setSavedFeedback(saved);
    } catch {
      setFeedbackError(true);
    } finally {
      setFeedbackPending(false);
    }
  };

  const agentName = message.senderName;
  const agentAvatar = isAI ? (config?.branding?.avatarUrl || message.senderAvatar) : message.senderAvatar;
  const isWorkspaceBrandAvatar = message.id === '__intro__' && Boolean(agentAvatar) && !config?.branding?.avatarUrl;
  // Flat pill is reserved for teammate_joined — the one and
  // only widget-visible routing event. Internal routing and escalation
  // events are filtered; their public handoff replies render normally.
  const showSystemPill = isSystem && message.systemEventType === 'teammate_joined';
  const displayName = isCustomer ? '' : (isAI ? (config?.aiDisplayName?.trim() || 'Helpin AI') : (agentName || config?.workspaceName || 'Support Agent'));
  const tooltipText = formatRelativeTime(message.createdAt);

  if (showSystemPill) {
    return (
      <div
        className="helpin-message-row helpin-message-row--system"
        role="listitem"
        aria-label={message.content}
      >
        <div className="helpin-system-message" data-tooltip={tooltipText}>
          {agentAvatar ? (
            <img src={agentAvatar} alt={agentName || ''} className="helpin-system-message-avatar" />
          ) : agentName ? (
            <span className="helpin-system-message-avatar helpin-system-message-avatar--placeholder">
              {agentName.charAt(0).toUpperCase()}
            </span>
          ) : null}
          <span className="helpin-system-message-text">{message.content}</span>
        </div>
      </div>
    );
  }

  return (
    <div
      className={`helpin-message-row ${isCustomer ? 'helpin-message-row--customer' : 'helpin-message-row--agent'} ${isFirstInGroup ? '' : 'helpin-message-row--consecutive'} ${message.clientId ? 'helpin-message-row--optimistic' : ''}`}
      role="listitem"
      aria-label={`${displayName || 'You'} message`}
    >
      {!isCustomer ? (
        <>
          {/* Agent: avatar + name row, shown only on first message */}
          {isFirstInGroup && (
            <div className="helpin-message-agent-header">
              {isWorkspaceBrandAvatar ? (
                <span className="helpin-message-avatar helpin-message-avatar--brand">
                  <LogoImg src={agentAvatar!} alt={displayName} className="helpin-message-brand-logo" colorScheme={config?.branding?.colorScheme} />
                </span>
              ) : isAI && !config?.branding?.avatarUrl && config?.branding?.logoUrl ? (
                // Same fallback as the conversation header: the brand logo before the built-in AI mark.
                <span className="helpin-message-avatar helpin-message-avatar--brand">
                  <LogoImg src={config.branding.logoUrl} alt={displayName} className="helpin-message-brand-logo" colorScheme={config.branding.colorScheme} />
                </span>
              ) : isAI && !config?.branding?.avatarUrl ? (
                <AskAgentAvatar />
              ) : agentAvatar ? (
                <LogoImg src={agentAvatar} alt={displayName} className="helpin-message-avatar" colorScheme={config?.branding?.colorScheme} />
              ) : displayName ? (
                <span className="helpin-message-avatar-placeholder">
                  {displayName.charAt(0).toUpperCase()}
                </span>
              ) : null}
              {displayName && (
                <span className="helpin-message-agent-name">{displayName}{isAI && config?.aiDisplayName?.trim() ? ' · AI' : ''}</span>
              )}
            </div>
          )}

          {/* Bubble — indented to align with name, timestamp on hover */}
          <div className="helpin-message-agent-bubble-wrap">
            {showBubble && (
              <div className={bubbleClass} data-tooltip={tooltipText}>
                <MessageContent message={message} />
                {message.isStreaming && <span className="helpin-streaming-cursor" aria-hidden="true" />}

                {message.viaChannel === 'email' && (
                  <div className="helpin-message-channel">Via email</div>
                )}

                {hasMeta && (
                  <div className="helpin-message-meta">
                    {hasSources && (
                      <button
                        type="button"
                        className="helpin-message-sources-trigger"
                        aria-expanded={sourcesOpen}
                        aria-controls={sourcesListId}
                        onClick={() => setSourcesOpen(open => !open)}
                      >
                        {formatSourceCount(message.sources!.length)}
                        <ChevronDownIcon size={12} strokeWidth={2.5} />
                      </button>
                    )}
                    {showAnswerFeedback && (
                      <div className="helpin-answer-feedback" aria-live="polite">
                        {answerFeedback !== undefined ? (
                          <span className="helpin-answer-feedback-thanks" aria-label={answerFeedback ? "You marked this answer helpful" : "You marked this answer unhelpful"}>Thanks for the feedback</span>
                        ) : (
                          <>
                            <span className="helpin-answer-feedback-label">{feedbackPending ? "Saving…" : feedbackError ? "Couldn’t save. Try again?" : "Helpful?"}</span>
                            <button
                              type="button"
                              className="helpin-answer-feedback-btn"
                              disabled={feedbackPending}
                              aria-label="This answer was helpful"
                              onClick={() => submitAnswerFeedback(true)}
                            >
                              <ThumbsUpIcon size={14} />
                            </button>
                            <button
                              type="button"
                              className="helpin-answer-feedback-btn"
                              disabled={feedbackPending}
                              aria-label="This answer was not helpful"
                              onClick={() => submitAnswerFeedback(false)}
                            >
                              <ThumbsDownIcon size={14} />
                            </button>
                          </>
                        )}
                      </div>
                    )}
                  </div>
                )}
                {hasSources && sourcesOpen && <SourceList id={sourcesListId} sources={message.sources!} />}

                {hasLinkPreviews && message.linkPreviews && (
                  <LinkPreviews previews={message.linkPreviews} outgoing={false} />
                )}

                {message.attachments && message.attachments.length > 0 && (
                  <FileAttachments attachments={message.attachments} />
                )}
              </div>
            )}
            {hasImages && message.attachments && (
              <ImageAttachments attachments={message.attachments} onImageClick={onImageClick} />
            )}
          </div>
        </>
      ) : (
        /* Customer bubble — right-aligned, no avatar */
        <>
          {showBubble && (
            <div className={bubbleClass} data-tooltip={tooltipText}>
              <MessageContent message={message} />
              {message.viaChannel === 'email' && (
                <div className="helpin-message-channel">Via email</div>
              )}
              {hasLinkPreviews && message.linkPreviews && (
                <LinkPreviews previews={message.linkPreviews} outgoing />
              )}
              {message.attachments && message.attachments.length > 0 && (
                <FileAttachments attachments={message.attachments} />
              )}
            </div>
          )}
          {hasImages && message.attachments && (
            <ImageAttachments attachments={message.attachments} onImageClick={onImageClick} />
          )}
        </>
      )}
    </div>
  );
};

import { FunctionComponent } from 'preact';
import { useColorScheme } from '../hooks/useColorScheme';
import type { WidgetConfig, WidgetQuickOption } from '../types';
import { resolveWelcomeMessage } from '../welcomeMessage';
import { LogoImg } from './LogoImg';
import { QuickReplies } from './QuickReplies';
import { XIcon } from './icons';

interface LauncherBubbleProps {
  config: WidgetConfig;
  onOpen: () => void;
  onSelect: (option: WidgetQuickOption) => void;
  onDismiss: () => void;
}

/** Greeting and quick options shown above the closed launcher. */
export const LauncherBubble: FunctionComponent<LauncherBubbleProps> = ({ config, onOpen, onSelect, onDismiss }) => {
  const avatar = config.branding?.avatarUrl || config.branding?.logoUrl;
  const greeting = resolveWelcomeMessage(config.branding?.welcomeMessage, Boolean(config.features?.aiFirst));
  const side = config.branding?.widgetPosition === 'bottom-left' ? 'left' : 'right';
  const colorScheme = useColorScheme(config.branding?.colorScheme);
  return (
    <div className={`helpin-launcher-bubble helpin-launcher-bubble--${side} helpin-theme-${colorScheme}`} role="region" aria-label={`Message from ${config.workspaceName || 'Support'}`}>
      <button type="button" className="helpin-launcher-bubble-dismiss" onClick={onDismiss} aria-label="Dismiss message">
        <XIcon size={14} />
      </button>
      {config.quickOptionsShowGreeting !== false && (
        <button type="button" className="helpin-launcher-bubble-greeting" onClick={onOpen}>
          {avatar && <LogoImg src={avatar} alt="" className="helpin-launcher-bubble-avatar" colorScheme={config.branding?.colorScheme} />}
          <span>{greeting}</span>
        </button>
      )}
      <QuickReplies config={config} onSelect={onSelect} />
    </div>
  );
};

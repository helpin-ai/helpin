import { FunctionComponent } from 'preact';
import { useColorScheme } from '../hooks/useColorScheme';
import type { WidgetConfig, WidgetQuickOption } from '../types';

interface QuickRepliesProps {
  config: WidgetConfig;
  onSelect: (option: WidgetQuickOption) => void;
  /** Inside the open widget rather than above the closed launcher. */
  inWindow?: boolean;
}

/**
 * Pill colors from the launcher color, the way Intercom derives its quick replies:
 * a pale tint of the color behind the color itself, or a darker shade of it when it is too light to read.
 * Dark themes use the launcher color itself, with a light shade of it as text (a dark shade for light colors).
 */
export function quickOptionColors(hex?: string, dark = false, inWindow = false): { background: string; color: string } | undefined {
  const match = /^#([0-9a-f]{6})$/i.exec(hex?.trim() ?? '');
  if (!match) return undefined;
  const value = parseInt(match[1], 16);
  const [r, g, b] = [(value >> 16) & 255, (value >> 8) & 255, value & 255].map((channel) => channel / 255);
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const delta = max - min;
  const lightness = (max + min) / 2;
  const saturation = delta === 0 ? 0 : delta / (1 - Math.abs(2 * lightness - 1));
  let hue = 0;
  if (delta) {
    hue = max === r ? ((g - b) / delta) % 6 : max === g ? (b - r) / delta + 2 : (r - g) / delta + 4;
    hue = Math.round(hue * 60 + 360) % 360;
  }
  const at = (l: number) => `hsl(${hue}, ${Math.round(saturation * 100)}%, ${Math.round(l * 100)}%)`;
  // Perceived brightness, so yellows get dark text even though their HSL lightness is mid.
  const bright = 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.6;
  // Near-black would vanish into the dark window, so there the pills take the welcome message grey (the CSS default).
  if (dark && inWindow && 0.2126 * r + 0.7152 * g + 0.0722 * b < 0.1) return undefined;
  if (dark) return { background: match[0], color: bright ? at(0.15) : at(0.9) };
  if (lightness > 0.9) return { background: at(0.85), color: at(0.3) };
  return { background: at(0.95), color: lightness < 0.35 ? match[0] : at(0.3) };
}

export const QuickReplies: FunctionComponent<QuickRepliesProps> = ({
  config,
  onSelect,
  inWindow = false,
}) => {
  // Same color as the launcher button, so the options always match it.
  const dark = useColorScheme(config.branding?.colorScheme) === 'dark';
  const colors = quickOptionColors(config.branding?.buttonColor || config.branding?.primaryColor || '#6366f1', dark, inWindow);
  return (
    <div className="helpin-quick-replies" role="group" aria-label="Quick options">
      {(config.quickOptions || []).map((option) => (
        <button
          key={option.id}
          type="button"
          className="helpin-quick-reply"
          style={colors}
          onClick={() => onSelect(option)}
        >
          {option.label}
        </button>
      ))}
    </div>
  );
};

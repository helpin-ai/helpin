export function normalizeHexColor(color: string | null | undefined): string | null {
  const value = color?.trim().replace(/^#/, '') ?? '';
  if (/^[0-9a-f]{3}$/i.test(value)) {
    return `#${value.split('').map((digit) => `${digit}${digit}`).join('').toLowerCase()}`;
  }
  return /^[0-9a-f]{6}$/i.test(value) ? `#${value.toLowerCase()}` : null;
}

export function hexToRgb(color: string) {
  const normalized = normalizeHexColor(color);
  if (!normalized) return null;
  return {
    r: Number.parseInt(normalized.slice(1, 3), 16),
    g: Number.parseInt(normalized.slice(3, 5), 16),
    b: Number.parseInt(normalized.slice(5, 7), 16),
  };
}

export function tintBg(color: string | null | undefined) {
  const normalized = normalizeHexColor(color);
  return normalized ? `${normalized}1f` : undefined;
}

export function tintBorder(color: string | null | undefined) {
  const normalized = normalizeHexColor(color);
  return normalized ? `${normalized}40` : undefined;
}

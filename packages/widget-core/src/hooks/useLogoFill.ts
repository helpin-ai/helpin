import { useEffect, useState } from 'preact/hooks';

export type LogoFill = 'light' | 'dark' | null;

const SAMPLE_SIZE = 32;
// Per logo URL: average brightness of its visible pixels, or null when it is opaque or unreadable.
const brightnessCache = new Map<string, Promise<number | null>>();

/**
 * Average brightness (0 to 1) of a logo's visible pixels from RGBA data.
 * Returns null for logos without real transparency: they bring their own background.
 */
export function logoBrightness(pixels: Uint8ClampedArray): number | null {
  let visible = 0;
  let total = 0;
  for (let i = 0; i < pixels.length; i += 4) {
    if (pixels[i + 3] < 128) continue;
    visible += 1;
    total += (0.2126 * pixels[i] + 0.7152 * pixels[i + 1] + 0.0722 * pixels[i + 2]) / 255;
  }
  const pixelCount = pixels.length / 4;
  if (!visible || visible / pixelCount > 0.95) return null;
  return total / visible;
}

/** A neutral circle behind the logo only when it would blend into the widget background. */
export function logoFillFor(brightness: number | null, scheme: 'light' | 'dark'): LogoFill {
  if (brightness === null) return null;
  if (scheme === 'dark' && brightness < 0.3) return 'light';
  if (scheme === 'light' && brightness > 0.75) return 'dark';
  return null;
}

function measure(src: string): Promise<number | null> {
  return new Promise((resolve) => {
    const image = new Image();
    image.crossOrigin = 'anonymous';
    image.onload = () => {
      try {
        const canvas = document.createElement('canvas');
        canvas.width = SAMPLE_SIZE;
        canvas.height = SAMPLE_SIZE;
        const context = canvas.getContext('2d');
        if (!context) return resolve(null);
        context.drawImage(image, 0, 0, SAMPLE_SIZE, SAMPLE_SIZE);
        resolve(logoBrightness(context.getImageData(0, 0, SAMPLE_SIZE, SAMPLE_SIZE).data));
      } catch {
        // A logo from another site without CORS can't be read: show it without a fill.
        resolve(null);
      }
    };
    image.onerror = () => resolve(null);
    image.src = src;
  });
}

/** Which neutral fill, if any, keeps this logo visible on the current widget background. */
export function useLogoFill(src: string | undefined, scheme: 'light' | 'dark'): LogoFill {
  const [brightness, setBrightness] = useState<number | null>(null);
  useEffect(() => {
    setBrightness(null);
    if (!src || typeof document === 'undefined') return;
    let active = true;
    if (!brightnessCache.has(src)) brightnessCache.set(src, measure(src));
    void brightnessCache.get(src)!.then((value) => {
      if (active) setBrightness(value);
    });
    return () => {
      active = false;
    };
  }, [src]);
  return logoFillFor(brightness, scheme);
}

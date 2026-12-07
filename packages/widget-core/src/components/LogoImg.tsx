import { FunctionComponent } from 'preact';
import { useColorScheme } from '../hooks/useColorScheme';
import { useLogoFill } from '../hooks/useLogoFill';
import type { WidgetConfig } from '../types';

interface LogoImgProps {
  src: string;
  alt: string;
  className: string;
  colorScheme?: NonNullable<WidgetConfig['branding']>['colorScheme'];
}

/** A logo or avatar that gets a neutral circle behind it only when it would blend into the background. */
export const LogoImg: FunctionComponent<LogoImgProps> = ({ src, alt, className, colorScheme }) => {
  const fill = useLogoFill(src, useColorScheme(colorScheme));
  return <img src={src} alt={alt} className={fill ? `${className} helpin-logo-fill helpin-logo-fill--${fill}` : className} />;
};

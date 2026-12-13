import { useEffect, useState } from 'react';

export function useResendCooldown(initialSeconds = 0) {
  const [seconds, setSeconds] = useState(initialSeconds);
  const [until, setUntil] = useState(() => initialSeconds ? Date.now() + initialSeconds * 1000 : 0);

  useEffect(() => {
    if (!until) return;
    const timer = window.setInterval(() => {
      const remaining = Math.max(0, Math.ceil((until - Date.now()) / 1000));
      setSeconds(remaining);
      if (!remaining) window.clearInterval(timer);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [until]);

  function start(duration = 60) {
    setSeconds(duration);
    setUntil(Date.now() + duration * 1000);
  }

  return { seconds, start };
}

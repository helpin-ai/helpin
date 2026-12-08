import { useEffect, useMemo } from 'react';
import { useSupportBuiltinInboxViews } from '@/hooks/queries/useSupport';
import { useSupportInboxStore } from '@/stores/supportInboxStore';

/**
 * Loads the saved filters of the built-in inbox views into the inbox store.
 * The web sidebar also calls it on every page so the filters are ready
 * before the inbox opens.
 */
export function useSupportBuiltinViewFilters(workspaceId: string, enabled = true) {
  const setBuiltinViewFilters = useSupportInboxStore((state) => state.setBuiltinViewFilters);
  const { data: builtinViews } = useSupportBuiltinInboxViews(workspaceId, enabled);
  const builtinViewFilterMap = useMemo(
    () => Object.fromEntries(
      (builtinViews ?? [])
        .filter((view) => view.view_key)
        .map((view) => [view.view_key as string, view.filters]),
    ),
    [builtinViews],
  );

  useEffect(() => {
    setBuiltinViewFilters(builtinViewFilterMap);
  }, [builtinViewFilterMap, setBuiltinViewFilters]);
}

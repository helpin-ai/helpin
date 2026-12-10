export const activityReferenceId = /\b[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\b/i;

export function readableTaskAction(action: string) {
  if (!activityReferenceId.test(action)) return action;
  if (/^moved this (?:task|story) to /i.test(action)) return 'changed the task state';
  return action.replace(new RegExp(activityReferenceId, 'gi'), '(unavailable)');
}

// Older task events carry their display values only in their action sentence.
export function taskActionValues(action: string): string[] {
  const change = action.match(/^moved this task from (?:team|epic|sprint) (.+?) to (.+)$/i)
    ?? action.match(/^(?:changed .+?|moved this task) from (.+?) to (.+)$/i);
  if (change) return change.slice(1);
  const single = action.match(/^(?:created this task in|moved this task to|assigned owner|set requester to|assigned this task to team|removed (?:owner|requester)|(?:added this task to|removed this task from) (?:epic|sprint|team)|set (?:estimate|due date) to) (.+)$/i);
  return single ? [single[1]] : [];
}

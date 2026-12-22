import type { AIExecutionPolicySnapshot } from "@/lib/services/aiConnectionService";

export function aiUsagePricingText(
  policy?: AIExecutionPolicySnapshot,
  { inModelChooser = false } = {},
): string | null {
  if (inModelChooser || policy?.mode !== "community") return null;
  return "Usage is billed by your provider account. Helpin adds no token fee.";
}

import { useContext } from "react";
import { AIModelsPricingContext } from "./AIModelsPricingContext";
import { aiUsagePricingText } from "@edition/ai";
import type { AIConnectionPolicyView } from "@/lib/services/aiConnectionService";
import { AISetupHelp } from "./AISetupHelp";

export function AIConnectionPolicyNotice({
  policy,
  label,
  inModelChooser = false,
}: {
  policy?: AIConnectionPolicyView;
  label?: string;
  inModelChooser?: boolean;
}) {
  const sharedPricing = useContext(AIModelsPricingContext);
  if (!policy) return null;
  if (!policy.allowed)
    return (
      <span className="block text-xs text-quiet-text-secondary" role="status">
        {label ? `${label}: ` : ""}
        {policy.message || "Unavailable for new runs."}
      </span>
    );
  const pricing = aiUsagePricingText(policy.pricing, { inModelChooser });
  return pricing && pricing !== sharedPricing ? <AISetupHelp label={label ? `${label} usage details` : "Usage details"} description={pricing} /> : null;
}

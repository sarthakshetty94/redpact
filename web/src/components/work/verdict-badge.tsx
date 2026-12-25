import { CircleCheck, CircleHelp, CircleX, Clock3, Minus } from "lucide-react";
import type { State } from "@/api/generated/evidence";
import { Badge } from "@/components/ui/badge";

const verdicts = {
  ready: [CircleCheck, "Ready", "success"],
  blocked: [CircleX, "Blocked", "destructive"],
  stale: [Clock3, "Stale", "secondary"],
  unverified: [CircleHelp, "Unverified", "secondary"],
  none: [Minus, "No verdict", "secondary"],
} as const;

export function VerdictBadge({ state }: { state: State | null }) {
  const [Icon, label, variant] = verdicts[state ?? "none"];
  return (
    <Badge variant={variant}>
      <Icon aria-hidden="true" />
      {label}
    </Badge>
  );
}

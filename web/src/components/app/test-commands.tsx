import type { ReactNode } from "react";
import { Empty, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import type { TestListed } from "@/api/generated/config";

export type Command = Pick<TestListed, "name" | "command" | "dir" | "uses"> & Partial<Pick<TestListed, "timeout">>;

export function Row({ label, description, children }: { label: string; description?: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 py-4">
      <div>
        <p className="font-medium break-all">{label}</p>
        {description && <p className="mt-1 text-xs text-muted-foreground">{description}</p>}
      </div>
      {children}
    </div>
  );
}

export function TestCommands({ tests }: { tests: Command[] }) {
  return (
    <div className="divide-y">
      {tests.length ? (
        tests.map((test) => (
          <Row
            key={test.name}
            label={test.name}
            description={[test.dir ?? "Repository root", test.timeout, test.uses?.length ? "Uses " + test.uses.join(", ") : ""]
              .filter(Boolean)
              .join(" · ")}
          >
            <code className="rounded-md bg-muted px-2 py-1 text-xs break-all">{test.command}</code>
          </Row>
        ))
      ) : (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>No tests configured</EmptyTitle>
          </EmptyHeader>
        </Empty>
      )}
    </div>
  );
}

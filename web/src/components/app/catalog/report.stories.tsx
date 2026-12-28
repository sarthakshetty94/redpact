import type { Meta, StoryObj } from "@storybook/react-vite";
import { useMemo, useState } from "react";
import type { WorktreeApp } from "@/api/generated/checkout";
import { Button } from "@/components/ui/button";
import { ready } from "@/components/work/examples";
import { ReviewOverview } from "../review-overview";

import { rows } from "../review-examples";
import { DiffPreview, stats } from "./diff-preview";
import { TestsPreview } from "./tests-preview";

const title = "Keep the selected test run after refresh";
const body =
  "The selected run now stays open when you refresh the page. Each worktree remembers its own selection.\n\nIf a saved run is no longer available, the latest run opens instead.";
const running = { mysql: { 3306: "127.0.0.1:55101" }, redis: { 6379: "127.0.0.1:55102" }, web: { 8080: "127.0.0.1:55103" } };
type Services = "running" | "stopped" | "starting" | "failed";
type AppState = WorktreeApp["state"];
type Scenario = "requested" | "markdown" | "ready" | "blocked" | "stale" | "html" | "empty" | "loading" | "error";

// "stopped" starts them after a moment, "starting" never ends and
// "failed" always fails, once Start is pressed. Stop turns all off again.
function usePower(services: Services) {
  const [on, setOn] = useState(services === "running");
  const session = useMemo(() => (on ? { services: running } : { stoppedServices: Object.keys(running) }), [on]);
  async function power(verb: "start" | "stop") {
    if (services === "starting") {
      await new Promise(() => {});
    }
    await new Promise((resolve) => setTimeout(resolve, 1200));
    if (services === "failed") {
      throw new Error("not ready");
    }
    setOn(verb === "start");
  }
  return { session, power };
}

const appServices = { mysql: running.mysql, redis: running.redis };
const failure = "the build exited with code 1:\nsrc/run-list.tsx(41,7): error TS2322: Type 'string' is not assignable to type 'number'.";

// The app and its services start and stop with one button. A start that
// failed took its services down again. "changed" runs older files than the
// worktree has; a Restart takes them as they are.
function useApp(initial?: AppState | "changed") {
  const [shown, setState] = useState(initial);
  const state = shown === "changed" ? "running" : shown;
  const session = useMemo(
    () => (state === "running" || state === "starting" ? { services: appServices } : { stoppedServices: Object.keys(appServices) }),
    [state],
  );
  const app = useMemo<WorktreeApp | undefined>(
    () =>
      state && {
        declared: true,
        state,
        url: state === "running" ? "http://127.0.0.1:55110" : undefined,
        detail: state === "failed" ? failure : undefined,
        sourceChanged: shown === "changed",
      },
    [state, shown],
  );
  if (!app) {
    return undefined;
  }
  async function onPower(verb: "start" | "stop") {
    if (verb === "start") {
      setState("starting");
    }
    await new Promise((resolve) => setTimeout(resolve, 1200));
    setState(verb === "start" ? "running" : "stopped");
  }
  return { app, onPower, session };
}

function ReportPreview({
  state = "ready",
  services = "running",
  app,
}: {
  state?: Scenario;
  services?: Services;
  app?: AppState | "changed";
}) {
  const { session, power } = usePower(services);
  const withApp = useApp(app);
  const request =
    state === "requested" ? "Redpact could not merge this branch into main: a.txt conflicts. Merge main into this branch." : "";
  const [target, setTarget] = useState<{ name: "Diff" | "Tests"; file?: string }>();
  const empty = state === "empty" || state === "loading" || state === "error";
  const blocked = state === "blocked";
  const html = state === "html";
  const text = html
    ? `<h3>Run selection</h3><p>${body}</p><button data-file="web/src/run-list.tsx">View run-list.tsx</button>`
    : state === "markdown"
      ? title +
        "\n\n## Verification\n\n- **Passed** all checks\n- Selected `run-41`\n\n~~~ts\nconst selected = 41\n~~~\n\n<em>Literal markup</em>"
      : title + "\n\n" + body;
  if (target) {
    return (
      <div className="flex h-dvh flex-col">
        <Button variant="ghost" size="sm" className="m-2 self-start" onClick={() => setTarget(undefined)}>
          Back to overview
        </Button>
        <div className="min-h-0 flex-1 overflow-auto">
          {target.name === "Tests" ? <TestsPreview state={blocked ? "failed" : "passed"} /> : <DiffPreview filePath={target.file} />}
        </div>
      </div>
    );
  }
  return (
    <div className="relative flex h-dvh bg-card">
      <div className="@container min-w-0 flex-1 overflow-auto">
        <ReviewOverview
          tree={{ ...rows[0], files: stats, report: state === "empty" ? null : rows[0].report }}
          view={
            empty
              ? null
              : {
                  version: 3,
                  state: request ? "draft" : "review",
                  versions: [
                    { version: 2, head: "39edc8d", submittedAt: "2026-12-09", summary: "Initial selection by branch." },
                    { version: 3, head: "20fa36e", submittedAt: "2026-12-10", summary: text },
                  ],
                  changeRequests: request
                    ? [{ id: 1, version: 3, body: request, at: "2026-12-10", open: true, by: "redpact", answeredBy: null }]
                    : [],
                  summary: {
                    format: html ? "html" : state === "markdown" ? "markdown" : "text",
                    text,
                    at: "2026-12-10",
                    stale: state === "stale",
                  },
                  facts: { files: { changed: 3, insertions: 4, deletions: 2 }, commits: ready.commits },
                }
          }
          title={empty ? "" : title}
          base="main"
          statusLabel={request ? "Changes requested" : empty ? undefined : state === "stale" ? "Stale" : blocked ? "Blocked" : "Ready"}
          tests={blocked ? 2 : 4}
          open={(name, file) => setTarget({ name, file })}
          loading={state === "loading"}
          failed={state === "error"}
          session={session}
          onPower={power}
          {...withApp}
        />
      </div>
    </div>
  );
}
const meta = {
  title: "Redpact/Worktree/Overview",
  component: ReportPreview,
  parameters: { layout: "fullscreen" },
  render: (args) => <ReportPreview key={args.state + "-" + args.services + "-" + args.app} {...args} />,
} satisfies Meta<typeof ReportPreview>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Ready: Story = {};
export const Blocked: Story = { args: { state: "blocked" } };
export const Stale: Story = { args: { state: "stale" } };
export const Html: Story = { args: { state: "html" } };
export const Empty: Story = { args: { state: "empty" } };
export const Loading: Story = { args: { state: "loading" } };
export const LoadError: Story = { args: { state: "error" } };

export const Markdown: Story = { args: { state: "markdown" } };

export const ChangesRequested: Story = { args: { state: "requested" } };

const pressStart: Story["play"] = async ({ canvas, userEvent }) => {
  await userEvent.click(await canvas.findByRole("button", { name: "Start" }));
};

export const ServicesStopped: Story = { args: { services: "stopped" } };
export const ServicesStarting: Story = { args: { services: "starting" }, play: pressStart };
export const ServicesFailed: Story = { args: { services: "failed" }, play: pressStart };

export const AppRunning: Story = { args: { app: "running" } };
export const AppSourceChanged: Story = { args: { app: "changed" } };
export const AppStarting: Story = { args: { app: "starting" } };
export const AppStopped: Story = { args: { app: "stopped" } };
export const AppFailed: Story = { args: { app: "failed" } };

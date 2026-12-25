import type { Test } from "@/api/generated/evidence";
import type { Commit } from "@/api/generated/report";

const passed: Test = {
  name: "Unit tests",
  command: "go test ./...",
  mode: "in-process",
  status: "finished",
  result: "passed",
  state: "healthy",
  exitCode: 0,
  durationMs: 8420,
};
const web: Test = { ...passed, name: "Web", command: "npm run check", durationMs: 3920 };
const failed: Test = { ...web, result: "failed", state: "new_failure", exitCode: 1, base: { result: "passed", exitCode: 0 } };
const commits: Commit[] = [
  { message: "Preserve the selected run on refresh", sha: "20fa36e", author: "Alex Kim", at: "2026-12-10T10:10:00Z", verdict: "ready" },
  { message: "List recent runs by worktree", sha: "39edc8d", author: "Alex Kim", at: "2026-12-10T09:10:00Z", verdict: null },
];
export const ready = {
  tests: [
    passed,
    web,
    { ...passed, name: "Lint", command: "golangci-lint run ./...", durationMs: 1220 },
    { ...passed, name: "Vet", command: "go vet ./...", durationMs: 785 },
  ],
  commits,
};
export const blocked = { tests: [failed, passed] };
export const running: { tests: Test[] } = {
  tests: [
    { name: "Unit tests", command: passed.command, mode: "in-process", status: "running" },
    { name: "Web", command: web.command, mode: "in-process", status: "queued" },
  ],
};

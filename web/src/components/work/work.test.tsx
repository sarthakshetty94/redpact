import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { CommitHistory } from "./commit-history";
import { TestResults } from "./test-results";
import { ready, blocked, running } from "./examples";

afterEach(cleanup);

it("compares failure with the base without interpreting command text", () => {
  render(<TestResults tests={blocked.tests} base="main" />);
  fireEvent.click(screen.getByRole("button", { name: /Web/ }));
  expect(screen.getByText("Exit code 1")).toBeDefined();
  expect(screen.getByText("Passed on main")).toBeDefined();
});

it("says when a failed test is also broken on the base", () => {
  render(<TestResults tests={[{ ...blocked.tests[0], state: "broken_on_base", base: { result: "failed", exitCode: 1 } }]} base="main" />);
  fireEvent.click(screen.getByRole("button", { name: /Web.*Failed/ }));
  expect(screen.getByText("Also failed on main")).toBeDefined();
});

it("shows tests that have not finished", () => {
  render(<TestResults tests={running.tests} />);
  expect(screen.getByText("Running")).toBeDefined();
  expect(screen.getByText("Queued")).toBeDefined();
});

it("labels only commits that have a verdict", () => {
  render(<CommitHistory commits={ready.commits} />);
  expect(screen.getByText("List recent runs by worktree")).toBeDefined();
  expect(screen.getAllByText("Ready")).toHaveLength(1);
});

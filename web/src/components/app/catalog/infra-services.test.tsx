import { cleanup, render, screen, within } from "@testing-library/react";
import { composeStories } from "@storybook/react-vite";
import { afterEach, expect, it } from "vitest";

import * as services from "./infra-services.stories";

afterEach(cleanup);

it("shows what a service is and what uses it without opening anything", () => {
  const { Default } = composeStories(services);
  render(<Default />);
  expect(screen.getByText("Repository nudge · Uses postgres")).toBeDefined();
  expect(screen.getByText("nudge/compose.yml")).toBeDefined();
  expect(screen.getByText("Used by app")).toBeDefined();
});

it("shows where an external service is and whether it answers", () => {
  const { ExternalServices } = composeStories(services);
  render(<ExternalServices />);
  const row = (name: string) => within(screen.getByText(name, { selector: "[data-slot=service-name]" }).closest("li")!);
  expect(row("prometheus").getByRole("link", { name: "http://localhost:9090" }).getAttribute("href")).toBe("http://127.0.0.1:9090");
  expect(row("prometheus").getByText("Reachable")).toBeDefined();
  expect(row("exporter").getByText("Not reachable")).toBeDefined();
  expect(row("llm").getByText("mock")).toBeDefined();
  // A browser cannot open a database.
  expect(row("warehouse").queryByRole("link")).toBeNull();
  expect(row("warehouse").getByText("postgres://warehouse.internal.example.com:5432")).toBeDefined();
});

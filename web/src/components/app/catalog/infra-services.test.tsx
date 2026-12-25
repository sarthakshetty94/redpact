import { cleanup, render, screen } from "@testing-library/react";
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

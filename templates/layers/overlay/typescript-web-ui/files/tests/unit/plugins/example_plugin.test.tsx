// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { Greeting } from "../../../src/plugins/example_plugin/index.tsx";

test("the greeting uses the configured word and the name", () => {
  const context = {
    config: { greeting: "Welcome" },
    api: () => {
      throw new Error("not used");
    },
  };
  render(<Greeting context={context} />);
  expect(screen.getByRole("status")).toHaveTextContent("Welcome!");
  fireEvent.change(screen.getByLabelText("Your name"), { target: { value: "<b>Sam</b>" } });
  expect(screen.getByRole("status")).toHaveTextContent("Welcome, <b>Sam</b>!");
});

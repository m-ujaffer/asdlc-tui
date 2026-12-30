// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { App } from "../../src/App.jsx";

test("the page greets by name and shows markup as text", () => {
  render(<App />);
  fireEvent.change(screen.getByLabelText("Your name"), { target: { value: "<b>Sam</b>" } });
  expect(screen.getByRole("status").textContent).toBe("Hello, <b>Sam</b>!");
});

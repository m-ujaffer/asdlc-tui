// @vitest-environment jsdom
// Fails when the code and model/ disagree. `make verify-model` runs it.
import { existsSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { parse } from "yaml";
import { installedPlugins } from "../../src/core/plugins.ts";

interface Link {
  readonly requirement_id: string;
  readonly model_element_id: string;
  readonly source_path: string;
  readonly test_case_id: string;
  readonly status: string;
}

const read = (name: string) => parse(readFileSync(`model/${name}`, "utf8"));
const component = read("component-slice.yaml");
const links: Link[] = read("traceability.yaml").links;
const plugins = installedPlugins();

test("the pages are those in ui-routes.yaml", () => {
  const byPath = (a: { path: string }, b: { path: string }) => a.path.localeCompare(b.path);
  const pages = plugins.flatMap(({ plugin }) =>
    plugin.pages.map(({ path, title }) => ({ path, title, plugin: plugin.name })),
  );
  expect(pages.sort(byPath)).toEqual(read("contracts/ui-routes.yaml").routes.sort(byPath));
});

test("plugins call only the interfaces that the model lists under consumes", () => {
  const consumed = component.consumes.map((item: { name: string }) => item.name);
  for (const { plugin } of plugins) {
    expect(consumed, plugin.name).toEqual(expect.arrayContaining([...plugin.apis]));
  }
});

test("every requirement has a link", () => {
  const mapped = links.map((link) => link.requirement_id);
  expect(mapped).toEqual(
    expect.arrayContaining(
      component.requirements.map((requirement: { id: string }) => requirement.id),
    ),
  );
});

test("every link points at a real element, source and test", () => {
  for (const link of links) {
    expect(component.element_ids, link.requirement_id).toContain(link.model_element_id);
    expect(existsSync(link.source_path), `${link.requirement_id}: ${link.source_path}`).toBe(true);
    const [file = "", name = ""] = link.test_case_id.split("::");
    const source = existsSync(file) ? readFileSync(file, "utf8") : "";
    const call = link.status === "planned" ? "test.fails" : "test";
    expect(source, `${link.requirement_id}: ${link.status}`).toContain(`${call}("${name}"`);
  }
});

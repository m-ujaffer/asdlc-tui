// Checks that YAML and JSON files can be parsed. The pre-commit hook calls it.
import { readFileSync } from "node:fs";
import { parseAllDocuments } from "yaml";

let failed = false;
for (const file of process.argv.slice(2)) {
  const text = readFileSync(file, "utf8");
  const problems = file.endsWith(".json")
    ? jsonProblems(text)
    : parseAllDocuments(text).flatMap((document) => document.errors.map((error) => error.message));
  for (const problem of problems) {
    failed = true;
    console.error(`${file}: ${problem}`);
  }
}
process.exitCode = failed ? 1 : 0;

function jsonProblems(text) {
  try {
    JSON.parse(text);
    return [];
  } catch (error) {
    return [error.message];
  }
}

import fs from "node:fs";
import path from "node:path";
import ts from "typescript";

type Baseline = {
  go?: Record<string, number>;
  ts?: Record<string, number>;
};

type Comment = { pos: number; end: number; text: string };

const frontendDir = path.resolve(import.meta.dir, "..");
const repoRoot = path.resolve(frontendDir, "..");
const srcRoot = path.join(frontendDir, "src");
const baselinePath = path.join(repoRoot, ".commentlint-baseline.json");

const DIRECTIVE_PATTERNS = [
  /^\/\/\/\s*<reference\b/,
  /^\/\/\s*@ts-(expect-error|ignore|nocheck)\b/,
  /^\/\*\s*@ts-(expect-error|ignore|nocheck)\b/,
  /^\/\/\s*eslint-(disable|enable)\b/,
  /^\/\*\s*eslint-(disable|enable)\b/,
  /^\/\/\s*prettier-ignore\b/,
  /^\/\*\s*prettier-ignore\b/,
  /^\/\/\s*@vite-ignore\b/,
  /^\/\/\s*biome-ignore\b/,
  /^\/\/\s*@__PURE__\b/,
  /^\/\*\s*[@#]__PURE__\s*\*\//,
  /^\/\/\s*(istanbul|c8)\s+ignore\b/,
  /^\/\*\s*(istanbul|c8)\s+ignore\b/,
];

function isDirective(text: string): boolean {
  return DIRECTIVE_PATTERNS.some((re) => re.test(text));
}

function collectComments(fileName: string, text: string): Comment[] {
  const kind = fileName.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const sf = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, kind);
  const found: Comment[] = [];
  const seen = new Set<number>();
  const add = (ranges: readonly ts.CommentRange[] | undefined) => {
    if (!ranges) return;
    for (const r of ranges) {
      if (seen.has(r.pos)) continue;
      seen.add(r.pos);
      found.push({ pos: r.pos, end: r.end, text: text.slice(r.pos, r.end) });
    }
  };
  const visit = (node: ts.Node) => {
    add(ts.getLeadingCommentRanges(text, node.pos));
    add(ts.getTrailingCommentRanges(text, node.end));
    for (const child of node.getChildren(sf)) {
      if (child !== node) visit(child);
    }
  };
  add(ts.getLeadingCommentRanges(text, 0));
  visit(sf);
  add(ts.getTrailingCommentRanges(text, text.length));
  return found;
}

function walk(dir: string, out: string[]) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === "node_modules" || entry.name === "dist") continue;
      walk(full, out);
    } else if (entry.name.endsWith(".ts") || entry.name.endsWith(".tsx")) {
      out.push(full);
    }
  }
}

function readBaseline(): Baseline {
  try {
    const parsed = JSON.parse(fs.readFileSync(baselinePath, "utf8")) as Baseline;
    return { go: parsed.go ?? {}, ts: parsed.ts ?? {} };
  } catch {
    return { go: {}, ts: {} };
  }
}

function writeBaseline(b: Baseline) {
  const sorted = (m: Record<string, number>) =>
    Object.fromEntries(Object.entries(m).sort(([a], [b]) => a.localeCompare(b)));
  const normalized: Baseline = { go: b.go ?? {}, ts: sorted(b.ts ?? {}) };
  fs.writeFileSync(baselinePath, JSON.stringify(normalized, null, 2) + "\n");
}

const update = process.argv.includes("--update");
const force = process.argv.includes("--force");
const baseline = readBaseline();
const baselineTs = baseline.ts ?? {};

const files: string[] = [];
walk(srcRoot, files);
files.sort();

const actual: Record<string, number> = {};
let total = 0;
for (const file of files) {
  const text = fs.readFileSync(file, "utf8");
  const comments = collectComments(file, text).filter((c) => !isDirective(c.text));
  if (comments.length === 0) continue;
  const rel = path.relative(srcRoot, file).split(path.sep).join("/");
  actual[rel] = comments.length;
  total += comments.length;
}

const violations: string[] = [];
for (const [file, count] of Object.entries(actual)) {
  const allowed = baselineTs[file] ?? 0;
  if (count > allowed) {
    violations.push(file + ": " + count + " comment block(s), baseline allows " + allowed);
  }
}

if (violations.length > 0) {
  for (const v of violations) console.error("comment-lint: " + v);
  console.error("comment-lint: new TypeScript comments are banned; record design rationale in docs/adr/ instead");
  process.exit(1);
}

if (update) {
  if (!force) {
    for (const [file, count] of Object.entries(actual)) {
      if (count > (baselineTs[file] ?? 0)) {
        console.error("comment-lint: refusing to raise baseline for " + file + " (use --force to override)");
        process.exit(1);
      }
    }
  }
  writeBaseline({ ...baseline, ts: actual });
  console.log("comment-lint: updated baseline, " + Object.keys(actual).length + " file(s) with comments");
  process.exit(0);
}

if (total === 0) {
  console.log("comment-lint: 0 non-directive comments in " + files.length + " TypeScript files");
} else {
  console.log(
    "comment-lint: " + total + " comment block(s) within baseline across " + Object.keys(actual).length + " file(s)",
  );
}

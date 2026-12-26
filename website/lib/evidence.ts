import fs from "node:fs";
import path from "node:path";
import scoreSnapshot from "@/data/scores.json";
export const REPO = "https://github.com/Jwuthri/SelfJev";
export const JOURNAL = "https://jwuthri.github.io/SelfJev";
const root = path.resolve(process.cwd(), "..");
export const source = (file: string) => `${REPO}/blob/master/${file}`;
// reports/**/report.json are Git LFS files that Vercel does not fetch; the build reads
// this snapshot instead (regenerate with `node scripts/build-scores.mjs`).
type ImageGroup = { accuracy: number; n: number; kinds: number };
const scores: Record<string, { accuracy: number; n: number; groups?: Record<"trained" | "unseen", ImageGroup> }> = scoreSnapshot;
export const hasScore = (file: string) => file in scores;
export function score(file: string) {
  const report = scores[file];
  if (!report) throw new Error(`No score snapshot for ${file}; run node scripts/build-scores.mjs`);
  const accuracy = report.accuracy * 100;
  if (!Number.isFinite(accuracy)) throw new Error(`Invalid accuracy: ${file}`);
  return {
    value: accuracy,
    display: accuracy.toFixed(1),
    n: report.n,
    url: source(file),
  };
}
export function headlines() {
  return {
    eval2: score("reports/images_v1/eval2/report.json"),
    llm: score("reports/images_v1/eval_llm/report.json"),
    dev: score("reports/images_v1/test/report.json"),
    original: score("reports/qwen35_4b_tree_scratch_jevall_/eval2/report.json"),
    jev: score("reports/external/eval2/typesafe_jev-latest/report.json"),
  };
}
export function imageResults() {
  const file = "reports/images_v1/images_v1_images/report.json";
  const baselineFile = "reports/images_v1/base_cvs_d1_4b_images/report.json";
  const groups = scores[file]?.groups;
  const baselineGroups = scores[baselineFile]?.groups;
  if (!groups || !baselineGroups) throw new Error("Missing image groups; regenerate scores.json");
  const group = (key: "trained" | "unseen") => ({
    ...groups[key],
    display: (groups[key].accuracy * 100).toFixed(1),
    baseline: (baselineGroups[key].accuracy * 100).toFixed(1),
  });
  return { overall: score(file), baseline: score(baselineFile), trained: group("trained"), unseen: group("unseen") };
}
export type EvidenceRow = {
  id: string;
  name: string;
  base: string;
  architecture: string;
  eval2: number | null;
  dev: number;
  llm: number | null;
  urls: { eval2: string; dev: string; llm: string };
  current: boolean;
};
export function leaderboard(): EvidenceRow[] {
  // Jev's AI-review result is derived from stored predictions in the canonical
  // dataset, not an external report.json. Reuse the published audited export.
  const jevReviewFile = "weights/cvs_d1_4b/assets/chart-data.json";
  const chartData = JSON.parse(fs.readFileSync(path.join(root, jevReviewFile), "utf8"));
  const textOnlyReview = score("reports/cvs_d1_4b_treeserver/eval_llm/report.json");
  const jevReview = chartData.overview.find((entry: { source: string }) =>
    entry.source === "reports/cvs_d1_4b_treeserver/eval_llm/report.json");
  if (!jevReview || jevReview.n !== textOnlyReview.n ||
      Math.abs(jevReview.ours - textOnlyReview.value) > 0.000001 ||
      !Number.isFinite(jevReview.jev) || jevReview.jev < 0 || jevReview.jev > 100) {
    throw new Error("Jev AI-review export does not match the current evaluation suite");
  }
  const ledger = fs
    .readFileSync(path.join(root, "docs/experiments.md"), "utf8")
    .split("<!-- ledger:start -->")[1]
    .split("<!-- ledger:end -->")[0];
  return ledger
    .trim()
    .split("\n")
    .slice(2)
    .map((line) => {
      const c = line
        .split("|")
        .slice(1, -1)
        .map((s) => s.trim());
      const file = c[11].match(/\(\.\.\/(.*?)\)/)![1].replace(/\.md$/, ".json");
      const dev = score(file).value;
      const e2 =
        c[0] === "external"
          ? `reports/external/eval2/${file.split("/")[3]}/report.json`
          : `reports/${c[0]}/eval2/report.json`;
      const llm = `reports/${c[0]}/eval_llm/report.json`;
      const current = c[0] === "images_v1";
      const isJev = c[0] === "external" && c[1] === "~typesafe/jev-latest";
      return {
        id: c[0] === "external" ? c[1] : c[0],
        name: current
          ? "cvs-d1-4B · vision release"
          : c[0] === "cvs_d1_4b_treeserver"
            ? "cvs-d1-4B · text-only release"
          : c[0] === "qwen35_4b_tree_scratch_jevall_"
            ? "cvs-d1-4B · text-only original evaluation"
            : c[0] === "external"
              ? c[1].replace("~typesafe/", "").replace("openai/", "")
              : c[0],
        base: c[1],
        architecture: c[2],
        eval2: hasScore(e2) ? score(e2).value : null,
        dev,
        llm: isJev ? jevReview.jev : hasScore(llm) ? score(llm).value : null,
        urls: { dev: source(file), eval2: source(e2), llm: source(isJev ? jevReviewFile : llm) },
        current,
      };
    });
}
export type HardwareLatencyPoint = {
  tokens: number;
  questions: number;
  a10g: number;
  l40s: number;
  h100: number;
  memoryGb: number;
  before: { a10g: number; l40s: number; h100: number }; // the same cell with the version before (0.4.1)
};
export type MacLatencyPoint = { tokens: number; questions: number; ms: number };

export function macLatencyData(): MacLatencyPoint[] {
  const report = JSON.parse(fs.readFileSync(path.join(root, "reports/latency/mac_m5_pro_cvs_d1_4b.json"), "utf8"));
  if (report.meta.model.device !== "mps" || report.meta.model.model !== "Qwen/Qwen3.5-4B") {
    throw new Error("Unexpected local Mac benchmark model");
  }
  return report.cells.map((cell: { text_tokens: number; questions: number; median_ms: number; samples_ms: number[] }) => {
    if (cell.samples_ms.length !== 10) throw new Error("Mac benchmark needs 10 timed samples per cell");
    const sorted = [...cell.samples_ms].sort((a, b) => a - b);
    const median = (sorted[4] + sorted[5]) / 2;
    if (Math.abs(median - cell.median_ms) > 0.01) throw new Error("Mac benchmark median does not match its samples");
    return { tokens: cell.text_tokens, questions: cell.questions, ms: median };
  });
}

export const HARDWARE_TOKENS = [512, 2048, 8192, 16384, 32000];
export const HARDWARE_QUESTIONS = [1, 5, 10, 25, 50];

// cvs-d1-4b on TreeServer, `cvs-d1 bench`, one run per GPU: cvs-d1 0.4.2 on 2026-10-05 (reports/bench/cvs_d1_4b_qsweep_v042_summary.md)
// and, as `before`, 0.4.1 on 2026-09-30 (reports/bench/cvs_d1_4b_qsweep_summary.md).
// Values are in-process p50s (no network); memoryGb is peak reserved GPU memory, the largest of the three GPUs.
export function hardwareLatencyData(): HardwareLatencyPoint[] {
  type Row = { state_tokens: number; questions: number; candidates: number; type: string; e2e_ms_p50: number; cuda_peak_reserved_mb: number };
  const gpus = ["a10g", "l40s", "h100"] as const;
  const load = (prefix: string) => Object.fromEntries(gpus.map((key) => [
    key,
    (JSON.parse(fs.readFileSync(path.join(root, `reports/bench/${prefix}_${key}/bench.json`), "utf8")).rows as Row[])
      .filter((r) => r.candidates === 3 && r.type === "multiclass"),
  ])) as Record<(typeof gpus)[number], Row[]>;
  const [rows, old] = [load("cvs_d1_4b_qsweep_v042"), load("cvs_d1_4b_qsweep")];
  return HARDWARE_QUESTIONS.flatMap((questions) =>
    HARDWARE_TOKENS.map((tokens) => {
      const cell = (set: typeof rows, key: (typeof gpus)[number]) => {
        const r = set[key].find((x) => x.state_tokens === tokens && x.questions === questions);
        if (!r) throw new Error(`No bench row for ${key}, ${tokens} tokens, ${questions} questions`);
        return r;
      };
      const [a10g, l40s, h100] = gpus.map((key) => cell(rows, key));
      return {
        tokens, questions, a10g: a10g.e2e_ms_p50, l40s: l40s.e2e_ms_p50, h100: h100.e2e_ms_p50,
        memoryGb: Math.max(a10g.cuda_peak_reserved_mb, l40s.cuda_peak_reserved_mb, h100.cuda_peak_reserved_mb) / 1024,
        before: { a10g: cell(old, "a10g").e2e_ms_p50, l40s: cell(old, "l40s").e2e_ms_p50, h100: cell(old, "h100").e2e_ms_p50 },
      };
    }),
  );
}

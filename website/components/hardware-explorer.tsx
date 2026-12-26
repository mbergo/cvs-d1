"use client";

import Link from "next/link";
import { useState } from "react";
import { ArrowUpRight, Cpu } from "lucide-react";
import type { HardwareLatencyPoint, MacLatencyPoint } from "@/lib/evidence";

const inputSizes = [
  { tokens: 512, label: "Short" },
  { tokens: 2048, label: "Medium" },
  { tokens: 8192, label: "Long" },
  { tokens: 16384, label: "Very long" },
  { tokens: 32000, label: "32K" },
] as const;
const questionCounts = [1, 5, 10, 25, 50];
const hardware = [
  { key: "a10g", name: "A10G", memory: "24 GB", className: "a10g" },
  { key: "l40s", name: "L40S", memory: "48 GB", className: "l40s" },
  { key: "h100", name: "H100", memory: "80 GB", className: "h100" },
] as const;

export function HardwareExplorer({ data, mac }: { data: HardwareLatencyPoint[]; mac: MacLatencyPoint[] }) {
  const [tokens, setTokens] = useState(512);
  const [questions, setQuestions] = useState(1);
  const row = data.find((point) => point.tokens === tokens && point.questions === questions);
  const macRow = mac.find((point) => point.tokens === tokens && point.questions === questions);
  if (!row) return null;
  const maximum = Math.max(row.a10g, row.l40s, row.h100, row.before.a10g, row.before.l40s, row.before.h100);

  return (
    <div className="hardware-panel">
      <div className="hardware-header">
        <div>
          <span className="eyebrow">SELF-HOSTING / HARDWARE LATENCY</span>
          <h3>Choose the machine.</h3>
          <p>Typical processing time for one request with version 0.4.2, next to version 0.4.1. Lower is faster.</p>
        </div>
        <span className="hardware-model-tag">MEASURED LATENCY</span>
      </div>
      <div className="hardware-controls">
        <fieldset>
          <legend>Input length · {tokens.toLocaleString()} text tokens</legend>
          <div className="hardware-options">
            {inputSizes.map((item) => (
              <button key={item.tokens} type="button" aria-pressed={tokens === item.tokens} onClick={() => setTokens(item.tokens)}>
                {item.label}
              </button>
            ))}
          </div>
        </fieldset>
        <fieldset>
          <legend>Questions about the same text · {questions}</legend>
          <div className="hardware-options">
            {questionCounts.map((count) => (
              <button key={count} type="button" aria-pressed={questions === count} onClick={() => setQuestions(count)}>
                {count}
              </button>
            ))}
          </div>
        </fieldset>
      </div>
      <div className="hardware-results" aria-live="polite">
        {hardware.map((gpu) => {
          const [ms, before] = [row[gpu.key], row.before[gpu.key]];
          const ratio = before / ms;
          const change = ratio >= 1.05 ? `${ratio.toFixed(1)}× faster now` : ratio > 0.95 ? "about the same now" : `${Math.round((1 / ratio - 1) * 100)}% slower now`;
          return (
            <div className={`hardware-result ${gpu.className}`} key={gpu.key}>
              <div className="hardware-name"><strong>{gpu.name}</strong><span>{gpu.memory} GPU memory</span></div>
              <div className="hardware-compare">
                <div className="hardware-track" aria-hidden="true">
                  <i style={{ width: `${(before / maximum) * 100}%` }} />
                  <span style={{ width: `${(ms / maximum) * 100}%` }} />
                </div>
                <small>0.4.1: {Math.round(before).toLocaleString()} ms · {change}</small>
              </div>
              <strong className="hardware-time">{Math.round(ms).toLocaleString()}<small>ms</small></strong>
              <a href={`https://github.com/Jwuthri/SelfJev/blob/master/reports/bench/selfjev4b_qsweep_v042_${gpu.key}/bench.md`} aria-label={`${gpu.name} raw latency measurements`} title="Raw measurements"><ArrowUpRight size={15} /></a>
            </div>
          );
        })}
        <div className="hardware-result mac">
          <div className="hardware-name"><strong><Cpu size={16} /> M5 Pro</strong><span>48 GB unified · MPS</span></div>
          <p>Local Apple Silicon</p>
          <strong className="hardware-time">{macRow ? Math.round(macRow.ms).toLocaleString() : "—"}<small>{macRow ? "ms" : ""}</small></strong>
          <a href="https://github.com/Jwuthri/SelfJev/blob/master/reports/latency/mac_m5_pro_selfjev4b.json" aria-label="M5 Pro raw latency measurements" title="Mac benchmark report"><ArrowUpRight size={15} /></a>
        </div>
      </div>
      <div className="hardware-footer">
        <p>
          <strong>Peak GPU memory: {row.memoryGb.toFixed(1)} GB</strong>, the same on every GPU. cvs-d1-4B, median of up to 20 warmed
          runs, three answer options per question, network time excluded. A dash means that workload has not been measured.
          GPUs: version 0.4.2, October 5, 2026; the fainter bar is version 0.4.1. The M5 Pro was measured with an earlier version.
        </p>
        <Link href="/docs/hardware/#compare-measured-gpu-response-times">How we measured <ArrowUpRight size={14} /></Link>
      </div>
    </div>
  );
}

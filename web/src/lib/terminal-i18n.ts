import { useMemo } from "react";

import { useLocale, useTranslations } from "next-intl";

import type { Activity, TerminalInfo } from "@/lib/types";

// 실행 종료 행(kind="result")의 요약·상세는 플래너가 입력으로 다시 읽는 문자열이라
// 백엔드가 상류 원문(중국어)으로 남긴다(agent/terminalreason.go 의 terminalText). 백엔드는
// 같은 정보를 activity.metadata.terminal 에 구조화해 함께 보내고, 화면은 그 값으로
// 보는 사람의 언어에 맞춰 문구를 다시 그린다. 메타데이터가 없는 예전 행이나 zh 화면에서는
// null 을 돌려 원문을 그대로 쓰게 한다. 고정 문구에는 {id} 같은 중괄호가 있어 ICU 파싱을
// 거치지 않도록 t.raw 로 읽고, 값이 들어가는 틀 문장만 t() 로 포매팅한다.

// formatRunDuration 은 Go 의 roundDur 와 같은 규칙으로 실행 시간을 줄여 보여 준다.
export function formatRunDuration(ms: number): string {
  if (ms < 60_000) {
    const s = Math.round(ms / 100) / 10;
    return `${s}s`;
  }
  if (ms < 3_600_000) {
    const total = Math.round(ms / 1000);
    return `${Math.floor(total / 60)}m${total % 60}s`;
  }
  const minutes = Math.round(ms / 60_000);
  return `${Math.floor(minutes / 60)}h${minutes % 60}m0s`;
}

function firstLine(s: string, max: number): string {
  const line = s.split("\n", 1)[0] ?? "";
  return [...line].length > max ? `${[...line].slice(0, max).join("")}…` : line;
}

export function useTerminalText() {
  const t = useTranslations("terminalReason");
  const locale = useLocale();

  return useMemo(() => {
    const raw = (key: string) => t.raw(key) as string;

    const infoOf = (a: Activity): TerminalInfo | null => {
      if (locale === "zh") return null;
      return a.metadata?.terminal ?? null;
    };

    const cause = (info: TerminalInfo): { short: string; text: string } | null => {
      const code = info.abort_code;
      if (code && t.has(`cause.${code}.short`)) {
        return { short: raw(`cause.${code}.short`), text: raw(`cause.${code}.text`) };
      }
      if (info.abort_text) return { short: firstLine(info.abort_text, 80), text: info.abort_text };
      return null;
    };

    const hint = (reason: string) => (t.has(`hint.${reason}`) ? raw(`hint.${reason}`) : raw("hint.unknown"));

    const progress = (info: TerminalInfo) => {
      const parts: string[] = [];
      if (info.turns) parts.push(t("progress.turns", { n: info.turns }));
      if (info.duration_ms) parts.push(formatRunDuration(info.duration_ms));
      return parts.length ? t("progress.prefix", { parts: parts.join(" / ") }) : "";
    };

    const summaryOf = (info: TerminalInfo): string => {
      if (info.reason === "run_error") return t("summary.runError", { error: info.error ?? "" });
      if (info.aborted) {
        const stage = raw(`stage.${info.stage ?? "running"}`);
        return t("summary.aborted", {
          cause: cause(info)?.short ?? raw("noCause"),
          stage,
          progress: progress(info),
        });
      }
      if (info.reason === "max_turns" || info.reason === "timeout") {
        return t("summary.budget", { reason: info.reason, progress: progress(info) });
      }
      return t("summary.noText", { reason: info.reason, hint: firstLine(hint(info.reason), 80) });
    };

    // summary 는 목록·미리보기에 쓰는 한 줄 요약이다. 번역할 정보가 없으면 null.
    const summary = (a: Activity): string | null => {
      const info = infoOf(a);
      return info ? summaryOf(info) : null;
    };

    // detail 은 terminalText 의 Markdown 상세와 같은 구성으로 번역문을 만든다.
    // run_error 행의 상세는 오류 원문뿐이라 번역할 것이 없으므로 null.
    const detail = (a: Activity): string | null => {
      const info = infoOf(a);
      if (!info || info.reason === "run_error") return null;
      const lines: string[] = [summaryOf(info), ""];
      lines.push(`- **${raw("detail.state")}**: \`${info.reason}\` - ${hint(info.reason)}`);
      if (info.aborted) {
        const c = cause(info);
        if (c && info.abort_code) lines.push(`- **${raw("detail.abortReason")}** (\`${info.abort_code}\`): ${c.text}`);
        else lines.push(`- **${raw("detail.abortReason")}**: ${raw("detail.abortUnknown")}`);
      }
      if (info.error) lines.push(`- **${raw("detail.error")}**: \`${info.error}\``);
      if (info.aborted && info.partial_output) {
        lines.push(`- **${raw("detail.partial")}**:`, "", info.partial_output, "");
      }
      if (info.turns) lines.push(`- **${raw("detail.turns")}**: ${t("detail.turnsValue", { n: info.turns })}`);
      if (info.duration_ms) lines.push(`- **${raw("detail.duration")}**: ${formatRunDuration(info.duration_ms)}`);
      const i = a.input_tokens ?? 0;
      const o = a.output_tokens ?? 0;
      const cr = a.cache_read_tokens ?? 0;
      const cw = a.cache_write_tokens ?? 0;
      if (i + o + cr + cw > 0) {
        lines.push(`- **${raw("detail.tokens")}**: ${t("detail.tokensValue", { i, o, cr, cw })}`);
      }
      if (!info.tool) {
        lines.push(`- **${raw("detail.toolCalls")}**: ${raw("detail.toolNone")}`);
      } else if (info.tool_pending) {
        lines.push(
          `- **${raw("detail.toolPending")}**: \`${info.tool}\`${t("detail.toolPendingValue", {
            elapsed: formatRunDuration(info.tool_elapsed_ms ?? 0),
          })}`,
          "",
          "  ```json",
          `  ${info.tool_input ?? ""}`,
          "  ```",
        );
      } else {
        lines.push(`- **${raw("detail.toolDone")}**: \`${info.tool}\`${raw("detail.toolDoneValue")}`);
      }
      return lines.join("\n");
    };

    return { summary, detail };
  }, [t, locale]);
}

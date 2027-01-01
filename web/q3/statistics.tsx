import { useEffect, useRef, useState } from "react";
import { ArrowLeft, ChevronRight, Menu, RefreshCw } from "lucide-react";
import { api, errorMessage, type Metric, type View } from "./api";
import { labels } from "./usage";
import "./statistics.css";

type Buckets = Record<string, Metric[]>;
type Snapshot = {
  Now: number;
  Agents: {
    ID: string;
    Alias: string;
    Usage: Metric[] | null;
    Traffic?: { Hourly?: Buckets; Daily?: Buckets };
  }[];
};
const ranges = ["24시간", "7일", "30일", "90일", "전체"];
const n = (x: number) => x.toLocaleString("ko-KR");
const short = (x: number) =>
  x.toLocaleString("ko-KR", {
    notation: "compact",
    maximumFractionDigits: 1,
  });
const fields = [
  "Calls",
  "Reported",
  "Failed",
  "Cancelled",
  "Millis",
  "Input",
  "Output",
  "Total",
  "CacheRead",
  "CacheWrite",
  "CacheReadsReported",
  "CacheWritesReported",
  "CacheHitTokens",
  "CacheInputTokens",
] as const;
type Counts = Record<(typeof fields)[number], number>;
function sum(rows: Counts[]) {
  const total = {} as Counts;
  for (const key of fields) total[key] = rows.reduce((s, r) => s + r[key], 0);
  return total;
}
const rate = (r: Counts) =>
  r.CacheInputTokens
    ? ((100 * r.CacheHitTokens) / r.CacheInputTokens).toFixed(1) + "%"
    : "—";
const dateKey = (d: Date) =>
  [
    d.getFullYear(),
    String(d.getMonth() + 1).padStart(2, "0"),
    String(d.getDate()).padStart(2, "0"),
  ].join("-");

type Bucket = { label: string; rows: Metric[] };
function buckets(
  agents: Snapshot["Agents"],
  now: number,
  range: string,
): Bucket[] {
  if (range === "24시간") {
    return Array.from({ length: 24 }, (_, i) => {
      const h = Math.floor(now / 3600000) - 23 + i;
      const date = new Date(h * 3600000);
      return {
        label: dateKey(date) + " " + date.toTimeString().slice(0, 5),
        rows: agents.flatMap((a) => a.Traffic?.Hourly?.[h] ?? []),
      };
    });
  }
  const dates = agents
    .flatMap((a) => Object.keys(a.Traffic?.Daily ?? {}))
    .sort();
  if (range === "전체" && !dates.length) return [];
  const today = new Date(now);
  const start = new Date(today);
  if (range !== "전체") start.setDate(today.getDate() - parseInt(range) + 1);
  const first = range === "전체" ? dates[0] : dateKey(start);
  const end = dateKey(today);
  const monthly =
    range === "전체" && Date.parse(end) - Date.parse(first) > 90 * 86400000;
  const period = new Map<string, Metric[]>();
  const cursor = new Date(first + "T12:00:00");
  if (monthly) cursor.setDate(1);
  while (dateKey(cursor) <= end) {
    period.set(dateKey(cursor).slice(0, monthly ? 7 : 10), []);
    if (monthly) cursor.setMonth(cursor.getMonth() + 1);
    else cursor.setDate(cursor.getDate() + 1);
  }
  for (const a of agents)
    for (const [day, rows] of Object.entries(a.Traffic?.Daily ?? {}))
      period.get(day.slice(0, monthly ? 7 : 10))?.push(...rows);
  return Array.from(period, ([label, rows]) => ({ label, rows }));
}

type Point = Counts & { label: string };
function Trend({ points }: { points: Point[] }) {
  const [focus, setFocus] = useState("");
  const peak = Math.max(0, ...points.map((p) => p.Total));
  const selected =
    points.find((p) => p.label === focus) ??
    points.filter((p) => p.Calls).at(-1);
  const tick = (s: string) =>
    s.length > 10
      ? s.slice(11)
      : s.length === 7
        ? s
        : s.slice(-5).replace("-", "/");
  const show = (i: number) => (points[i] ? tick(points[i].label) : "");
  const label = (p: Point) =>
    p.label +
    " · " +
    n(p.Calls) +
    "회 · " +
    (p.Reported
      ? "입력 " +
        n(p.Input) +
        " · 출력 " +
        n(p.Output) +
        " · 캐시 읽기 " +
        (p.CacheReadsReported ? n(p.CacheRead) : "미제공") +
        " · 합계 " +
        n(p.Total)
      : "토큰 정보 없음");
  return (
    <section className="trend">
      <div className="stat-heading">
        <h2>토큰 추이</h2>
        <div className="stat-key">
          <span>일반 입력</span>
          <span>캐시 읽기</span>
          <span>출력</span>
          {points.some((p) => p.Total > p.Input + p.Output) && (
            <span>미분류</span>
          )}
        </div>
      </div>
      {peak > 0 ? (
        <>
          <div className="plot">
            {[1, 0.5, 0].map((x) => (
              <div
                className="grid-line"
                key={x}
                style={{ bottom: x * 100 + "%" }}
              >
                <small>{short(peak * x)}</small>
              </div>
            ))}
            {points.map((p) => {
              const read = Math.min(p.Input, p.CacheRead);
              return (
                <button
                  key={p.label}
                  aria-label={label(p)}
                  className={selected === p ? "bar current" : "bar"}
                  onMouseEnter={() => setFocus(p.label)}
                  onFocus={() => setFocus(p.label)}
                  onClick={() => setFocus(p.label)}
                >
                  {[
                    p.Input - read,
                    read,
                    p.Output,
                    Math.max(0, p.Total - p.Input - p.Output),
                  ].map((value, i) => (
                    <i key={i} style={{ height: (100 * value) / peak + "%" }} />
                  ))}
                </button>
              );
            })}
          </div>
          <div className="axis">
            {Array.from(
              new Set([0, Math.floor(points.length / 2), points.length - 1]),
              (i) => (
                <span key={i}>{show(i)}</span>
              ),
            )}
          </div>
          <p className="stat-detail">{selected && label(selected)}</p>
        </>
      ) : (
        <p className="stat-empty">이 기간에 시간별로 집계된 토큰이 없어요.</p>
      )}
    </section>
  );
}

type Entry = { id: string; name: string; values: Counts };
const descending = (a: Entry, b: Entry) =>
  b.values.Total - a.values.Total || b.values.Calls - a.values.Calls;
function Ledger({
  title,
  rows,
  choose,
}: {
  title: string;
  rows: Entry[];
  choose?: (id: string) => void;
}) {
  return (
    <section className="ledger">
      <h2>{title}별 사용량</h2>
      <div className="ledger-scroll" tabIndex={0}>
        <table aria-label={title + "별 사용량"}>
          <thead>
            <tr>
              {[
                title,
                "호출",
                "입력",
                "출력",
                "캐시 읽기",
                "쓰기",
                "적중률",
                "합계 토큰",
                "실패",
                "취소",
              ].map((k) => (
                <th key={k}>{k}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map(({ id, name, values: r }) => (
              <tr key={id}>
                <th scope="row">
                  {choose ? (
                    <button onClick={() => choose(id)}>
                      {name}
                      <ChevronRight size={14} />
                    </button>
                  ) : (
                    name
                  )}
                </th>
                <td>{n(r.Calls)}</td>
                <td>{r.Reported ? n(r.Input) : "—"}</td>
                <td>{r.Reported ? n(r.Output) : "—"}</td>
                <td>{r.CacheReadsReported ? n(r.CacheRead) : "—"}</td>
                <td>{r.CacheWritesReported ? n(r.CacheWrite) : "—"}</td>
                <td>{rate(r)}</td>
                <td>
                  <b>{r.Reported ? n(r.Total) : "—"}</b>
                </td>
                <td>{n(r.Failed)}</td>
                <td>{n(r.Cancelled)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function Dashboard({ data }: { data: Snapshot }) {
  const filters = useRef<HTMLDivElement>(null);
  const [agent, setAgent] = useState("");
  const [model, setModel] = useState("");
  const [role, setRole] = useState("");
  const [range, setRange] = useState("전체");
  const all = data.Agents.flatMap((a) => a.Usage ?? []);
  const models = Array.from(new Set(all.map((r) => r.Model))).sort();
  const kinds = Array.from(new Set(all.map((r) => r.Kind))).sort();
  const match = (r: Metric) =>
    (!model || r.Model === model) && (!role || r.Kind === role);
  const groups = data.Agents.map((a) => {
    const rows = (
      range === "전체"
        ? (a.Usage ?? [])
        : buckets([a], data.Now, range).flatMap((b) => b.rows)
    ).filter(match);
    return { id: a.ID, name: a.Alias, rows, values: sum(rows) };
  });
  const agents = data.Agents.filter((a) => !agent || a.ID === agent);
  const rows = groups
    .filter((g) => !agent || g.id === agent)
    .flatMap((g) => g.rows);
  const total = sum(rows);
  const points = buckets(agents, data.Now, range).map((b) => ({
    label: b.label,
    ...sum(b.rows.filter(match)),
  }));
  const undated = total.Calls - points.reduce((s, p) => s + p.Calls, 0);
  const by = (key: "Kind" | "Model", keys: string[]) =>
    keys
      .map((id) => ({
        id,
        name: key === "Kind" ? (labels[id] ?? id) : id,
        values: sum(rows.filter((r) => r[key] === id)),
      }))
      .filter((r) => r.values.Calls)
      .sort(descending);
  return (
    <>
      <div className="stat-filters" ref={filters}>
        <div className="range-switch" role="group" aria-label="조회 기간">
          {ranges.map((v) => (
            <button
              key={v}
              aria-pressed={v === range}
              onClick={() => setRange(v)}
            >
              {v}
            </button>
          ))}
        </div>
        <select
          aria-label="통계 에이전트"
          value={agent}
          onChange={(e) => setAgent(e.target.value)}
        >
          <option value="">전체 에이전트</option>
          {data.Agents.map((a) => (
            <option key={a.ID} value={a.ID}>
              {a.Alias}
            </option>
          ))}
        </select>
        <select
          aria-label="통계 모델"
          value={model}
          onChange={(e) => setModel(e.target.value)}
        >
          <option value="">전체 모델</option>
          {models.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </select>
        <select
          aria-label="통계 용도"
          value={role}
          onChange={(e) => setRole(e.target.value)}
        >
          <option value="">전체 용도</option>
          {kinds.map((k) => (
            <option key={k} value={k}>
              {labels[k] ?? k}
            </option>
          ))}
        </select>
      </div>
      <dl className="stat-summary">
        <div>
          <dt>총 토큰</dt>
          <dd>{total.Reported ? n(total.Total) : "—"}</dd>
          <small>토큰 미제공 {n(total.Calls - total.Reported)}회</small>
        </div>
        <div>
          <dt>호출 횟수</dt>
          <dd>{n(total.Calls)}</dd>
          <small>
            실패 {n(total.Failed)} · 취소 {n(total.Cancelled)}
          </small>
        </div>
        <div>
          <dt>캐시 적중률</dt>
          <dd>{rate(total)}</dd>
          <small>
            {total.CacheReadsReported
              ? "읽기 " + n(total.CacheRead) + " 토큰"
              : "캐시 읽기 미제공"}
          </small>
        </div>
        <div>
          <dt>평균 응답 시간</dt>
          <dd>
            {total.Calls
              ? (total.Millis / total.Calls / 1000).toFixed(2) + "초"
              : "—"}
          </dd>
          <small>누적 {n(Math.round(total.Millis / 1000))}초</small>
        </div>
      </dl>
      {!total.Calls ? (
        <p className="stat-empty">선택한 조건에 해당하는 호출이 없어요.</p>
      ) : (
        <>
          <div className="stat-plots">
            <Trend points={points} />
            <section className="role-bars">
              <h2>용도별 토큰</h2>
              {by("Kind", kinds).map(({ id, name, values: r }) => (
                <div key={id}>
                  <div>
                    <span>{name}</span>
                    <b>{r.Reported ? n(r.Total) : "미제공"}</b>
                  </div>
                  <progress value={r.Total} max={total.Total || 1} />
                </div>
              ))}
            </section>
          </div>
          {range === "전체" && undated > 0 && (
            <p className="stat-note">
              시각이 없는 이전 호출 {n(undated)}회는 전체 합계에만 포함됩니다.
            </p>
          )}
          {!agent && (
            <Ledger
              title="에이전트"
              rows={groups.sort(descending)}
              choose={(id) => {
                setAgent(id);
                filters.current?.scrollIntoView({ block: "nearest" });
                filters.current?.querySelector("select")?.focus();
              }}
            />
          )}
          <Ledger title="모델" rows={by("Model", models)} />
          <p className="stat-note">
            캐시 읽기와 쓰기는 입력에 포함됩니다. 적중률은 입력과 캐시 읽기를
            함께 보고한 호출을 기준으로 계산합니다.
          </p>
        </>
      )}
    </>
  );
}

export function Statistics({
  view,
  waiting,
  back,
  menu,
}: {
  view: View;
  waiting: boolean;
  back: () => void;
  menu: () => void;
}) {
  const [data, setData] = useState<Snapshot>();
  const [error, setError] = useState("");
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    let current = true;
    api<Snapshot>("statistics")
      .then((result) => {
        if (current) {
          setData(result);
          setError("");
        }
      })
      .catch((e) => {
        if (current) setError(errorMessage(e));
      });
    return () => {
      current = false;
    };
  }, [view, refresh]);
  return (
    <main className="workspace statistics">
      <header>
        <button className="icon menu" aria-label="대화 목록" onClick={menu}>
          <Menu />
        </button>
        <button
          className="icon"
          aria-label="대화로 돌아가기"
          title="대화로 돌아가기"
          onClick={back}
        >
          <ArrowLeft />
        </button>
        <h1>사용 통계</h1>
        {waiting && (
          <button className="context" onClick={back}>질문에 답하기</button>
        )}
        <button
          className="icon"
          aria-label="통계 새로고침"
          title="통계 새로고침"
          onClick={() => setRefresh((x) => x + 1)}
        >
          <RefreshCw />
        </button>
      </header>
      <div className="stats-scroll">
        <div className="stats-body">
          {error && <p role="alert">{error}</p>}
          {data ? (
            <Dashboard data={data} />
          ) : (
            !error && <p role="status">통계를 불러오고 있어요…</p>
          )}
        </div>
      </div>
    </main>
  );
}

import { useEffect, useState } from "react";
import {
  api,
  errorMessage,
  type Compaction,
  type LoomGC,
  type Selection,
  type View,
} from "./api";
import { LoomPreview } from "./loom-preview";
import "./usage.css";

type Item = { ID: string; Tool: string; Time: number; Size: number };
type Store = {
  Limit: number;
  Bytes: number;
  More: boolean;
  Entries?: Item[];
  GC: LoomGC;
  GCError?: string;
};
type Estimate = {
  Plan: string;
  Protected: number;
  Pending: number;
  ArtifactsRemoved: number;
  BytesReclaimed: number;
};
const n = (x: number) => x.toLocaleString("ko-KR");
const size = (x: number) =>
  x >= 1048576
    ? (x / 1048576).toFixed(1) + " MiB"
    : n(Math.ceil(x / 1024)) + " KiB";
export const labels: Record<string, string> = {
  chat: "대화",
  review: "회고",
  compact: "압축",
  embed: "임베딩",
  decisions: "Decisions",
};

const modes: Record<string, string> = {
  prefix: "대화에 이어 요약",
  detached: "별도 요청으로 요약",
  checkpoint: "작업 기억·요약 재사용",
  excerpts: "발췌문 사용",
};
const elapsed = (ms: number) =>
  ms < 1000 ? n(ms) + "ms" : n(ms / 1000) + "초";
function counts(r: Pick<Compaction, "Input" | "CacheRead">) {
  return `입력 ${r.Input ? n(r.Input) : "미제공"} · 캐시 읽기 ${r.CacheRead == null ? "미제공" : n(r.CacheRead)}`;
}
function CompactionLog({ rows }: { rows: Compaction[] }) {
  return (
    <details className="compaction-log">
      <summary>압축 기록 · {n(rows.length)}회</summary>
      {rows
        .slice()
        .reverse()
        .map((r, i) => (
          <article key={rows.length - i}>
            <small>
              {new Date(r.At).toLocaleString("ko-KR")} ·{" "}
              {r.Manual ? "수동" : "자동"}
            </small>
            <strong>
              {modes[r.Mode] ?? r.Mode} · {elapsed(r.Millis)}
            </strong>
            <p>
              입력 추정 {n(r.Before)} → {n(r.After)} 토큰
            </p>
            <small>{r.Model}</small>
            <p>
              압축{r.Calls > 1 && ` (${n(r.Calls)}회 합계)`} ·{" "}
              {r.Calls ? counts(r) : "모델 호출 없음"}
            </p>
            {r.Replay && (
              <>
                {r.Replay.Model !== r.Model && <small>{r.Replay.Model}</small>}
                <p>
                  이후 첫 응답 · {elapsed(r.Replay.Millis)}
                  <br />
                  {counts(r.Replay)}
                </p>
              </>
            )}
          </article>
        ))}
    </details>
  );
}

function Artifact({ item, scope }: { item: Item; scope: Selection }) {
  const [open, setOpen] = useState(false);
  return (
    <details onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        {item.Tool || "도구 결과"} · {size(item.Size)} ·{" "}
        {new Date(item.Time).toLocaleString("ko-KR")}
      </summary>
      {open && (
        <>
          <code>loom://{item.ID}</code>
          <LoomPreview id={item.ID} scope={scope} />
        </>
      )}
    </details>
  );
}
function Loom({ scope, locked }: { scope: Selection; locked: boolean }) {
  const [page, setPage] = useState(0);
  const [store, setStore] = useState<Store>();
  const [err, setError] = useState("");
  const [estimate, setEstimate] = useState<Estimate>();
  const [running, setRunning] = useState(false);
  const [message, setMessage] = useState("");
  const [refresh, setRefresh] = useState(0);
  async function collect(plan?: string) {
    setRunning(true);
    setMessage("");
    setEstimate(undefined);
    try {
      const result = await api<Estimate>(plan ? "loomGC" : "loomGCPreview", {
        ...scope,
        ID: plan,
      });
      if (plan) {
        setMessage(
          `${n(result.ArtifactsRemoved)}건을 정리해 ${size(result.BytesReclaimed)}를 확보했어요.`,
        );
        setPage(0);
        setRefresh((x) => x + 1);
      } else {
        setEstimate(result);
      }
    } catch (e) {
      setMessage(errorMessage(e));
      setRefresh((x) => x + 1);
    } finally {
      setRunning(false);
    }
  }
  useEffect(() => {
    let live = true;
    void api<Store>("loom", { ...scope, Offset: page * 50 })
      .then((x) => {
        if (live) setStore(x);
      })
      .catch((e) => {
        if (live) setError(errorMessage(e));
      });
    return () => {
      live = false;
    };
  }, [scope, page, refresh, locked]);
  if (err) return <p role="alert">{err}</p>;
  if (!store) return <p>저장소 확인 중…</p>;
  const left = Math.max(0, store.Limit - store.Bytes);
  return (
    <>
      <h3>
        {scope.Project ? "이 프로젝트" : "일반 대화"} · {size(left)} 남음
      </h3>
      <progress value={store.Bytes} max={store.Limit} />
      <p>
        {size(store.Bytes)} / {size(store.Limit)} · 자동 GC{" "}
        {store.GC.disabled
          ? "꺼짐"
          : `${n(store.GC.trigger_ratio * 100)}% 초과 시 ${n(store.GC.target_ratio * 100)}%까지`}
      </p>
      <section className="loom-gc" aria-label="수동 GC">
        <div className="row">
          <strong>수동 GC</strong>
          <button
            className="outline"
            disabled={running || locked}
            onClick={() => void collect()}
          >
            {running ? "처리 중…" : "예상 회수량 조회"}
          </button>
        </div>
        <p>
          참조 중인 자료와 생성 후 {n(store.GC.grace_hours)}시간 이내의 자료는
          보호해요.
        </p>
        {locked && <p>작업이 끝나면 정리할 수 있어요.</p>}
        {store.GCError && <p role="alert">{store.GCError}</p>}
        <div role="status">
          {estimate && (
            <p>
              정리 대상 {n(estimate.ArtifactsRemoved)}건 · 보호{" "}
              {n(estimate.Protected)}건 · 예상 회수량{" "}
              <strong>{size(estimate.BytesReclaimed)}</strong>
            </p>
          )}
          {message && <p>{message}</p>}
        </div>
        {estimate && estimate.ArtifactsRemoved > 0 && (
          <>
            <p>
              이 저장소의 정리 대상 전체를 삭제해요. 삭제한 원문은 복구할 수
              없어요.
            </p>
            <div className="row">
              <button
                className="outline"
                onClick={() => setEstimate(undefined)}
              >
                취소
              </button>
              <button
                className="delete-thread primary"
                disabled={locked || running}
                onClick={() => void collect(estimate.Plan)}
              >
                {n(estimate.ArtifactsRemoved)}건 삭제
              </button>
            </div>
          </>
        )}
        {estimate && estimate.Pending > 0 && !estimate.ArtifactsRemoved && (
          <button
            className="outline"
            disabled={locked || running}
            onClick={() => void collect(estimate.Plan)}
          >
            이전에 삭제하지 못한 파일 정리 재시도
          </button>
        )}
      </section>
      {left < store.Limit * 0.1 && (
        <p role="alert">
          저장소가 거의 찼어요. 환경 설정 → 도구에서 한도를 늘릴 수 있어요.
        </p>
      )}
      {store.Entries?.map((item) => (
        <Artifact key={item.ID} item={item} scope={scope} />
      ))}
      {!store.Entries?.length && <p>저장된 도구 결과가 없어요.</p>}
      {(page > 0 || store.More) && (
        <div className="row">
          {[-1, 1].map((d) => (
            <button
              key={d}
              disabled={d < 0 ? !page : !store.More}
              onClick={() => {
                setStore(undefined);
                setPage(page + d);
              }}
            >
              {d < 0 ? "이전" : "다음"}
            </button>
          ))}
        </div>
      )}
    </>
  );
}
export function Usage({
  storageLocked,
  view,
  scope,
  compact,
  locked,
  showStatistics,
}: {
  view: View;
  scope: Selection;
  compact: () => void;
  locked: boolean;
  storageLocked: boolean;
  showStatistics: () => void;
}) {
  const [tab, setTab] = useState(scope.Session ? 0 : 1);
  const w = view.Window;
  const rows = (tab === 0 ? view.SessionUsage : view.Usage) ?? [];
  const total = rows.reduce((x, r) => x + r.Total, 0);
  const missing = rows.reduce((x, r) => x + r.Calls - r.Reported, 0);
  const cacheInput = rows.reduce((sum, r) => sum + r.CacheInputTokens, 0);
  const cacheHits = rows.reduce((sum, r) => sum + r.CacheHitTokens, 0);
  return (
    <div className="usage">
      <h2>사용량과 저장소</h2>
      <nav>
        {["현재 대화", "에이전트 전체", "Loom"].map((label, i) => (
          <button
            key={label}
            aria-pressed={tab === i}
            disabled={!scope.Session && i === 0}
            onClick={() => setTab(i)}
          >
            {label}
          </button>
        ))}
      </nav>
      {tab === 2 ? (
        <Loom key={JSON.stringify(scope)} scope={scope} locked={storageLocked} />
      ) : (
        <>
          {tab === 0 && (
            <>
              <div className="row">
                <h3>문맥</h3>
                <button
                  className="outline"
                  disabled={locked || !!view.Executing}
                  onClick={compact}
                >
                  지금 압축
                </button>
              </div>
              {w.Limit > 0 ? (
                <>
                  <progress max={w.Limit} value={w.Used} />
                  <p>
                    {w.Model} · 문맥 사용량 추정 {n(w.Used)} / {n(w.Limit)} 토큰
                    · 85%에서 자동 압축
                    {w.Estimated && " · 첨부파일 사용량은 모델 응답 후 보정됩니다."}
                  </p>
                </>
              ) : (
                <p>첫 대화 요청 후 문맥 사용량을 확인할 수 있어요.</p>
              )}
              {!!view.Compactions?.length && (
                <CompactionLog rows={view.Compactions} />
              )}
            </>
          )}
          <div className="row">
            <h3>보고된 토큰 {n(total)}</h3>
            <button className="outline" onClick={showStatistics}>
              사용 통계 열기
            </button>
          </div>
          {cacheInput > 0 && (
            <p>
              캐시 적중률 {((100 * cacheHits) / cacheInput).toFixed(1)}% ·
              입력과 캐시 읽기를 함께 보고한 {n(cacheInput)}토큰 중{" "}
              {n(cacheHits)}토큰 재사용
            </p>
          )}
          <p>
            토큰 수 미제공 {n(missing)}회 · 취소와 실패를 포함한 누적
            호출입니다.
          </p>
          {rows.map((r) => (
            <article key={JSON.stringify([r.Kind, r.Model])}>
              <strong>
                {labels[r.Kind] || r.Kind} · {r.Model}
              </strong>
              <p>
                {n(r.Calls)}회 · {(r.Millis / 1000).toFixed(1)}초 · 실패{" "}
                {r.Failed} · 취소 {r.Cancelled}
              </p>
              {r.Reported > 0 && (
                <small>
                  입력 {n(r.Input)} · 출력 {n(r.Output)} · 합계 {n(r.Total)}
                </small>
              )}
              {r.CacheReadsReported > 0 || r.CacheWritesReported > 0 ? (
                <p>
                  캐시 읽기 {r.CacheReadsReported ? n(r.CacheRead) : "미제공"} ·
                  쓰기 {r.CacheWritesReported ? n(r.CacheWrite) : "미제공"}
                  {r.CacheInputTokens > 0 &&
                    ` · 적중률 ${((100 * r.CacheHitTokens) / r.CacheInputTokens).toFixed(1)}%`}
                </p>
              ) : (
                r.Kind !== "embed" && <p>캐시 통계 미제공</p>
              )}
            </article>
          ))}
        </>
      )}
    </div>
  );
}

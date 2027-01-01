import { useEffect, useState, type ReactNode } from "react";
import {
  ChevronRight,
  ClipboardList,
  Compass,
  FileText,
  IdCard,
  PanelRightClose,
  Sprout,
  type LucideIcon,
} from "lucide-react";
import {
  api,
  errorMessage,
  name,
  type Selection,
  type SessionContext,
  type View,
  type WorkItem,
} from "./api";

function Group({ icon: Icon, title, children }: {
  icon: LucideIcon;
  title: string;
  children: ReactNode;
}) {
  return (
    <details className="rail-group" open>
      <summary>
        <Icon aria-hidden="true" />
        {title}
        <ChevronRight className="rail-arrow" aria-hidden="true" />
      </summary>
      <div className="rail-body">{children}</div>
    </details>
  );
}

function WorkList({ label, items }: { label: string; items?: WorkItem[] }) {
  if (!items?.length) return null;
  const rows = (
    <ul>
      {items.slice().reverse().map((item) => (
        <li key={item.id}>
          <div>{item.text}</div>
          {item.next_action && <small>다음 행동 · {item.next_action}</small>}
          {item.result && <small>결과 · {item.result}</small>}
          {item.source && <small>출처 · {item.source}</small>}
        </li>
      ))}
    </ul>
  );
  return items.length > 3 ? (
    <details className="rail-more">
      <summary>{label} {items.length}건</summary>
      {rows}
    </details>
  ) : (
    <div>
      <h4>{label}</h4>
      {rows}
    </div>
  );
}

const summaryLabels = {
  current_request: "사용자 요청",
  active_work: "진행 중인 일",
  previous_work: "완료한 일",
  facts: "확인한 사실",
};

function Summary({ data }: { data: SessionContext }) {
  if (!data.Compacted) return <small>아직 이 대화를 압축하지 않았어요.</small>;
  const groups = Object.entries(summaryLabels).filter(
    ([key]) => data.Summary?.[key]?.length,
  );
  return (
    <>
      {groups.map(([key, label]) => (
        <div key={key}>
          <h4>{label}</h4>
          <ul>
            {data.Summary?.[key].map((text, i) => <li key={i}>{text}</li>)}
          </ul>
        </div>
      ))}
      {data.SummaryText && <div>{data.SummaryText}</div>}
      {!groups.length && !data.SummaryText && (
        <small>별도 요약문 없이 기존 기록을 재사용했어요.</small>
      )}
      {data.Notes && (
        <details className="rail-more">
          <summary>함께 보존한 메모</summary>
          <div>{data.Notes}</div>
        </details>
      )}
    </>
  );
}

const fields = {
  name: "이름",
  address: "사용자 호칭",
  style: "말투",
  preference: "선호",
  relationship: "관계",
};

function Profile({ profile }: { profile: View["Profile"] }) {
  const rows = Object.entries(fields).filter(([key]) => profile?.[key]);
  if (!rows.length) return <small>대화에서 배운 이름과 호칭, 선호가 여기에 표시돼요.</small>;
  return (
    <dl>
      {rows.map(([key, label]) => (
        <div key={key}><dt>{label}</dt><dd>{profile[key]}</dd></div>
      ))}
    </dl>
  );
}

function Traits({ traits, values }: { traits: View["Traits"]; values?: boolean }) {
  const items = traits?.filter((t) =>
    values ? t.Kind === "value" : ["persona", "relationship"].includes(t.Kind),
  );
  if (!items?.length) return <small>{values ? "아직 형성된 가치관이 없어요." : "아직 회고에서 배운 성격이나 관계가 없어요."}</small>;
  return (
    <ul>
      {items.map((t) => (
        <li key={String(t.Project) + "/" + t.ID}>
          <div>{t.Text}</div>
          <small>{t.Project ? "이 프로젝트" : "에이전트 공통"}</small>
          {!!t.Evidence?.length && (
            <details className="rail-more">
              <summary>근거가 된 말 {t.Evidence.length}건</summary>
              {t.Evidence.map((text, i) => <blockquote key={i}>{text}</blockquote>)}
            </details>
          )}
        </li>
      ))}
    </ul>
  );
}

type RailProps = {
  view: View;
  alias: string;
  selection: Selection;
  version?: number;
  close: () => void;
};

export function ContextRail({ view, alias, selection, version, close }: RailProps) {
  const [data, setData] = useState<SessionContext>();
  const [error, setError] = useState("");
  const { Agent, Session, Project } = selection;
  // The parent keys this panel by agent and session. Refresh on committed view
  // changes and work updates, never for individual streaming text chunks.
  useEffect(() => {
    if (!Session) return;
    let current = true;
    void api<SessionContext>("sessionContext", { Agent, Session }).then(
      (snapshot) => {
        if (current) {
          setData(snapshot);
          setError("");
        }
      },
      (e) => {
        if (current) setError(errorMessage(e));
      },
    );
    return () => { current = false; };
  }, [Agent, Session, version, view]);

  const work = data?.Work;
  return (
    <section role="complementary" className="context-rail" aria-label="컨텍스트">
      <div className="rail-heading">
        <h2>컨텍스트</h2>
        <button className="icon" title="사이드바 접기" aria-label="사이드바 접기" onClick={close}>
          <PanelRightClose />
        </button>
      </div>
      <div className="rail-scroll">
        <h3>현재 대화 <span title={Project}>{Project ? name(Project) : "일반 대화"}</span></h3>
        {error ? <p className="error" role="alert">{error}</p> : !Session ? (
          <p>대화를 시작하면 작업 기억과 압축 요약이 여기에 표시돼요.</p>
        ) : !data ? <p role="status">대화 기록을 불러오고 있어요.</p> : (
          <>
            <Group icon={ClipboardList} title="작업 기억">
              {data.Objective && <div><h4>현재 목표</h4>{data.Objective}</div>}
              <WorkList label="진행 중" items={work?.active_work} />
              <WorkList label="완료" items={work?.previous_work} />
              <WorkList label="확인한 사실" items={work?.facts} />
              {!data.Objective && !work?.revision && <small>아직 기록한 작업이 없어요.</small>}
            </Group>
            <Group icon={FileText} title="압축 요약">
              <Summary data={data} />
            </Group>
          </>
        )}
        <h3>에이전트 <span title={alias}>{alias}</span></h3>
        <Group icon={IdCard} title="프로필">
          <Profile profile={data?.Profile ?? view.Profile} />
        </Group>
        <Group icon={Sprout} title="성격과 관계">
          <Traits traits={view.Traits} />
        </Group>
        <Group icon={Compass} title="가치관">
          <Traits traits={view.Traits} values />
        </Group>
      </div>
    </section>
  );
}

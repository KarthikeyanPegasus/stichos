import { useEffect, useState } from "react";
import { ApiError, HelpTopic, Me, OnboardingGuide, helpApi } from "./api";

type Props = {
  me: Me;
  page: string;
  onClose: () => void;
  onNavigate: (page: string) => void;
};

export function HelpPanel({ me, page, onClose, onNavigate }: Props) {
  const [guide, setGuide] = useState<OnboardingGuide | null>(null);
  const [topics, setTopics] = useState<HelpTopic[]>([]);
  const [openTopic, setOpenTopic] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [seeding, setSeeding] = useState(false);

  useEffect(() => {
    Promise.all([helpApi.guide(), helpApi.topics()])
      .then(([guideRes, topicRes]) => { setGuide(guideRes.data); setTopics(topicRes.data); })
      .catch((err) => setError(err instanceof ApiError ? err.message : "Could not load help."));
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") onClose(); };
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => { document.removeEventListener("keydown", onKey); document.body.style.overflow = ""; };
  }, []);

  async function complete(topic: HelpTopic) {
    try {
      await helpApi.complete(topic.key);
      setTopics((items) => items.map((item) => item.key === topic.key ? { ...item, completed: true } : item));
      setNotice(`${topic.title} marked complete.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not save progress.");
    }
  }

  async function seedSampleData() {
    setSeeding(true); setError(null); setNotice(null);
    try {
      const result = await helpApi.seedSampleData();
      setNotice(result.data.status === "already_seeded" ? "Sample data already exists." : `Sample order ${result.data.order_number} created.`);
      setGuide((current) => current ? { ...current, sample_seeded: true } : current);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create sample data.");
    } finally { setSeeding(false); }
  }

  const canManage = me.permissions.includes("settings.manage");
  const contextual = topics.filter((topic) => topic.module === page || topic.module === "general");

  return (
    <div className="help-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <aside className="help-panel" role="dialog" aria-modal="true" aria-label="Help and onboarding">
        <header className="help-head">
          <div><span className="eyebrow">Help &amp; onboarding</span><h2>{guide?.title ?? "Getting started"}</h2><p className="muted small">{guide?.description}</p></div>
          <button className="icon-btn" onClick={onClose} aria-label="Close help">×</button>
        </header>

        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}

        {guide && (
          <section className="help-section">
            <div className="help-progress"><span>Guide progress</span><strong>{guide.completed_topics}/{guide.total_topics} topics</strong></div>
            <ol className="help-steps">
              {guide.steps.map((step) => (
                <li key={step.title}>
                  <div><strong>{step.title}</strong><p className="muted small">{step.body}</p></div>
                  <button className="link small" onClick={() => { onNavigate(step.page); onClose(); }}>Open</button>
                </li>
              ))}
            </ol>
            {canManage && !guide.sample_seeded && (
              <button className="btn btn-ghost btn-sm" onClick={() => void seedSampleData()} disabled={seeding}>
                {seeding ? "Creating…" : "Create sample customer and order"}
              </button>
            )}
          </section>
        )}

        <section className="help-section">
          <h3>Contextual help</h3>
          {contextual.length === 0 ? <p className="muted small">No topics for this page.</p> : (
            <ul className="help-topics">
              {contextual.map((topic) => (
                <li key={topic.key} className={topic.completed ? "completed" : ""}>
                  <button className="help-topic-toggle" onClick={() => setOpenTopic(openTopic === topic.key ? null : topic.key)}>
                    <span><strong>{topic.title}</strong><small>{topic.summary}</small></span>
                    <span className={`badge ${topic.completed ? "badge-success" : "badge-info"}`}>{topic.completed ? "Done" : "Open"}</span>
                  </button>
                  {openTopic === topic.key && (
                    <div className="help-topic-body">
                      <p>{topic.body}</p>
                      {Array.isArray(topic.steps) && topic.steps.length > 0 && (
                        <ol>{topic.steps.map((step, index) => <li key={index}>{step}</li>)}</ol>
                      )}
                      {!topic.completed && <button className="btn btn-ghost btn-sm" onClick={() => void complete(topic)}>Mark complete</button>}
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="help-section">
          <h3>All topics</h3>
          <ul className="help-all-topics">
            {topics.map((topic) => (
              <li key={topic.key}><button className="link small" onClick={() => setOpenTopic(topic.key)}>{topic.title}</button><span className={`badge ${topic.completed ? "badge-success" : "badge-neutral"}`}>{topic.completed ? "Done" : topic.module}</span></li>
            ))}
          </ul>
        </section>
      </aside>
    </div>
  );
}

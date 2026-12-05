import { useEffect, useMemo, useState } from "react";
import { ApiError, GanttStage, productionGanttApi } from "./api";
import { addDaysISO, formatDate, todayISO } from "./format";

function datesBetween(from: string, to: string) {
  const dates: string[] = [];
  const start = new Date(from + "T00:00:00");
  const end = new Date(to + "T00:00:00");
  for (let date = start; date <= end; date = new Date(date.getTime() + 86400000)) {
    dates.push(date.toISOString().slice(0, 10));
  }
  return dates;
}

function dayDiff(from: string, to: string) {
  return Math.round((new Date(to + "T00:00:00").getTime() - new Date(from + "T00:00:00").getTime()) / 86400000);
}

export function ProductionGantt({ canEdit }: { canEdit: boolean }) {
  const [stages, setStages] = useState<GanttStage[]>([]);
  const [conflicts, setConflicts] = useState(0);
  const [from] = useState(addDaysISO(-7));
  const [to] = useState(addDaysISO(21));
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [dragging, setDragging] = useState<{ id: string; duration: number } | null>(null);

  const days = useMemo(() => datesBetween(from, to), [from, to]);

  async function load() {
    try {
      const result = await productionGanttApi.get(from, to);
      setStages(result.data.stages); setConflicts(result.data.conflicts);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load the production plan."); }
  }
  useEffect(() => { void load(); }, [from, to]);

  async function drop(event: React.DragEvent<HTMLDivElement>, stage: GanttStage) {
    event.preventDefault();
    if (!dragging || dragging.id !== stage.id) return;
    const rect = event.currentTarget.getBoundingClientRect();
    const index = Math.max(0, Math.min(days.length - 1, Math.floor(((event.clientX - rect.left) / rect.width) * days.length)));
    const start = days[index];
    const end = addDaysISO(dayDiff(todayISO(), start) + dragging.duration);
    await reschedule(stage, start, end, false);
    setDragging(null);
  }

  async function reschedule(stage: GanttStage, start: string, end: string, force: boolean) {
    setError(null); setNotice(null);
    try {
      await productionGanttApi.schedule(stage.id, start, end, force);
      setNotice(`${stage.order_number} · ${stage.stage_name} moved to ${formatDate(start)} → ${formatDate(end)}.`);
      await load();
    } catch (err) {
      if (!force && err instanceof ApiError && err.status === 422) {
        if (window.confirm("This move conflicts with another stage for the same worker or work center. Schedule anyway?")) {
          await reschedule(stage, start, end, true);
        }
        return;
      }
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not reschedule the stage.");
    }
  }

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <section className="card">
        <div className="card-head"><div><h3>Visual production plan</h3><p className="muted">Drag a bar to move a stage while keeping its duration. Conflicts with the same worker or work center are flagged.</p></div>
          <span className={`badge ${conflicts > 0 ? "badge-danger" : "badge-success"}`}>{conflicts} conflict{conflicts === 1 ? "" : "s"}</span>
        </div>
        <div className="gantt-wrap">
          <div className="gantt-header" style={{ gridTemplateColumns: `220px repeat(${days.length}, minmax(28px, 1fr))` }}>
            <span className="gantt-label">Stage</span>
            {days.map((day) => <span key={day} className={`gantt-day ${day === todayISO() ? "today" : ""}`}>{day.slice(8)}<small>{new Date(day + "T00:00:00").toLocaleDateString(undefined, { month: "short" })}</small></span>)}
          </div>
          {stages.length === 0 ? <p className="muted">No stages in this window.</p> : stages.map((stage) => {
            const startIndex = Math.max(0, dayDiff(from, stage.planned_start));
            const endIndex = Math.min(days.length - 1, dayDiff(from, stage.planned_end));
            const span = Math.max(1, endIndex - startIndex + 1);
            const duration = Math.max(0, dayDiff(stage.planned_start, stage.planned_end));
            return (
              <div key={stage.id} className="gantt-row" style={{ gridTemplateColumns: `220px repeat(${days.length}, minmax(28px, 1fr))` }}
                onDragOver={(event) => { if (dragging) event.preventDefault(); }}
                onDrop={(event) => void drop(event, stage)}>
                <div className="gantt-label">
                  <strong>{stage.order_number}</strong>
                  <small>{stage.stage_name} · {stage.worker}{stage.work_center ? ` · ${stage.work_center}` : ""}</small>
                </div>
                <div className="gantt-track" style={{ gridColumn: `2 / span ${days.length}` }}>
                  {days.map((day) => <span key={day} className={day === todayISO() ? "today" : ""} />)}
                  <button type="button" draggable={canEdit}
                    className={`gantt-bar status-${stage.status}`}
                    style={{ left: `${(startIndex / days.length) * 100}%`, width: `${(span / days.length) * 100}%` }}
                    title={`${stage.stage_name}: ${formatDate(stage.planned_start)} → ${formatDate(stage.planned_end)}`}
                    onDragStart={() => setDragging({ id: stage.id, duration })}
                    onDragEnd={() => setDragging(null)}
                  >
                    {stage.stage_name}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      </section>
    </div>
  );
}

import { FormEvent, useEffect, useState } from "react";
import { ApiError, Me, Skill, skillApi, TrainingRecord, Worker } from "./api";
import { formatDate, todayISO } from "./format";

type Props = { me: Me; worker: Worker; onClose: () => void };

export function WorkerSkills({ me, worker, onClose }: Props) {
  const [skills, setSkills] = useState<Skill[]>([]);
  const [assigned, setAssigned] = useState<Record<string, { proficiency: string; years_experience: string }>>({});
  const [training, setTraining] = useState<TrainingRecord[]>([]);
  const [trainingForm, setTrainingForm] = useState({ title: "", provider: "", training_date: todayISO(), expiry_date: "", status: "completed", notes: "" });
  const [skillForm, setSkillForm] = useState({ code: "", name: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("workforce.edit");

  async function load() {
    try {
      const [all, mine, records] = await Promise.all([
        skillApi.list(), skillApi.workerSkills(worker.id), skillApi.training(worker.id),
      ]);
      setSkills(all.data); setTraining(records.data);
      setAssigned(Object.fromEntries(mine.data.map((item) => [item.skill_id,
        { proficiency: item.proficiency, years_experience: item.years_experience }])));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load skills."); }
  }
  useEffect(() => { void load(); }, [worker.id]);

  function toggle(skillID: string, checked: boolean) {
    const next = { ...assigned };
    if (checked) next[skillID] = { proficiency: "intermediate", years_experience: "" };
    else delete next[skillID];
    setAssigned(next);
  }

  async function saveSkills() {
    setError(null); setNotice(null);
    try {
      await skillApi.setWorkerSkills(worker.id, Object.entries(assigned).map(([skillID, value]) => ({
        skill_id: skillID, proficiency: value.proficiency, years_experience: value.years_experience,
      })));
      setNotice("Skill matrix saved."); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save skills."); }
  }

  async function addSkill(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try { await skillApi.create(skillForm); setSkillForm({ code: "", name: "" }); await load(); setNotice("Skill added."); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the skill."); }
  }

  async function addTraining(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await skillApi.addTraining(worker.id, trainingForm);
      setTrainingForm({ ...trainingForm, title: "", provider: "", expiry_date: "", notes: "" });
      await load(); setNotice("Training record added.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add training."); }
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="modal-card" role="dialog" aria-modal="true" aria-label={`Skills for ${worker.name}`}>
        <div className="card-head"><div><h3>Skills & training · {worker.name}</h3><p className="muted">Skill matrix and training evidence for capacity planning.</p></div><button className="icon-btn" onClick={onClose} aria-label="Close">×</button></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        <div className="subsection">
          <h4>Skill matrix</h4>
          <div className="table-wrap"><table>
            <thead><tr><th>Use</th><th>Skill</th><th>Proficiency</th><th className="num">Years</th></tr></thead>
            <tbody>{skills.map((skill) => {
              const value = assigned[skill.id];
              return (
                <tr key={skill.id}><td><input type="checkbox" checked={Boolean(value)} disabled={!canEdit}
                  onChange={(event) => toggle(skill.id, event.target.checked)} /></td>
                  <td><strong>{skill.name}</strong><div className="muted small mono">{skill.code}</div></td>
                  <td><select value={value?.proficiency ?? "intermediate"} disabled={!canEdit || !value}
                    onChange={(event) => setAssigned({ ...assigned, [skill.id]: { ...value!, proficiency: event.target.value } })}>
                    <option value="beginner">Beginner</option><option value="intermediate">Intermediate</option>
                    <option value="advanced">Advanced</option><option value="expert">Expert</option>
                  </select></td>
                  <td className="num"><input inputMode="decimal" value={value?.years_experience ?? ""} disabled={!canEdit || !value}
                    onChange={(event) => setAssigned({ ...assigned, [skill.id]: { ...value!, years_experience: event.target.value } })} /></td>
                </tr>
              );
            })}</tbody>
          </table></div>
          {canEdit && <div className="form-actions"><button className="btn btn-primary btn-sm" type="button" onClick={() => void saveSkills()}>Save skill matrix</button></div>}
          {canEdit && (
            <form className="inline-form" onSubmit={addSkill}>
              <label>Code<input value={skillForm.code} onChange={(event) => setSkillForm({ ...skillForm, code: event.target.value })} required /></label>
              <label>Name<input value={skillForm.name} onChange={(event) => setSkillForm({ ...skillForm, name: event.target.value })} required /></label>
              <button className="btn btn-ghost btn-sm" type="submit">Add skill</button>
            </form>
          )}
        </div>

        <div className="subsection">
          <h4>Training records</h4>
          {training.length === 0 ? <p className="muted">No training records.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th>Training</th><th>Provider</th><th>Date</th><th>Expiry</th><th>Status</th></tr></thead>
              <tbody>{training.map((record) => (
                <tr key={record.id}><td>{record.title}</td><td>{record.provider || "—"}</td>
                  <td>{formatDate(record.training_date)}</td><td>{record.expiry_date ? formatDate(record.expiry_date) : "—"}</td>
                  <td><span className={`badge ${record.status === "expired" ? "badge-danger" : record.status === "completed" ? "badge-success" : "badge-warning"}`}>{record.status}</span></td></tr>
              ))}</tbody>
            </table></div>
          )}
          {canEdit && (
            <form className="stack" onSubmit={addTraining}>
              <div className="form-grid">
                <label>Title<input value={trainingForm.title} onChange={(event) => setTrainingForm({ ...trainingForm, title: event.target.value })} required /></label>
                <label>Provider<input value={trainingForm.provider} onChange={(event) => setTrainingForm({ ...trainingForm, provider: event.target.value })} /></label>
                <label>Date<input type="date" value={trainingForm.training_date} onChange={(event) => setTrainingForm({ ...trainingForm, training_date: event.target.value })} required /></label>
                <label>Expiry<input type="date" value={trainingForm.expiry_date} onChange={(event) => setTrainingForm({ ...trainingForm, expiry_date: event.target.value })} /></label>
                <label>Status<select value={trainingForm.status} onChange={(event) => setTrainingForm({ ...trainingForm, status: event.target.value })}>
                  <option value="completed">Completed</option><option value="scheduled">Scheduled</option><option value="expired">Expired</option><option value="cancelled">Cancelled</option>
                </select></label>
                <label>Notes<input value={trainingForm.notes} onChange={(event) => setTrainingForm({ ...trainingForm, notes: event.target.value })} /></label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Add training</button></div>
            </form>
          )}
        </div>
      </div>
    </div>
  );
}

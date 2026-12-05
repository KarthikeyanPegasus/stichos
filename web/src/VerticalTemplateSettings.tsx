import { useEffect, useState } from "react";
import { ApiError, Me, VerticalTemplate, verticalTemplateApi } from "./api";

type Props = { me: Me };

export function VerticalTemplateSettings({ me }: Props) {
  const [templates, setTemplates] = useState<VerticalTemplate[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canApply = me.permissions.includes("production.create");

  useEffect(() => { verticalTemplateApi.list().then((result) => setTemplates(result.data)).catch(() => undefined); }, []);

  async function apply(template: VerticalTemplate) {
    setError(null); setNotice(null);
    try {
      const result = await verticalTemplateApi.apply(template.key);
      setNotice(`${template.name} route ${result.data.route_code} created with ${result.data.stages} stages.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not apply the template.");
    }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Industry route templates</h4><p className="muted">Start with a knitting, dyeing, stitching or garment route. Applying creates a normal editable production route.</p></div><span className="badge badge-info">{templates.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <ul className="compact-list">{templates.map((template) => (
        <li key={template.key}>
          <div>
            <strong>{template.name}</strong>
            <span className="muted small"> · {template.route_name} · {template.stages.length} stages</span>
            <div className="muted small">{template.description}</div>
            <div className="muted small">{template.stages.map((stage) => stage.name).join(" → ")}</div>
          </div>
          {canApply && <button className="btn btn-ghost btn-sm" onClick={() => void apply(template)}>Create route</button>}
        </li>
      ))}</ul>
    </div>
  );
}

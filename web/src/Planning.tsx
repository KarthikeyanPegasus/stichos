import { FormEvent, useEffect, useState } from "react";
import { ApiError, BOM, BOMRequirement, Material, Me, Product, opsApi, planningApi } from "./api";
import { humanize, statusTone } from "./format";

type Props = { me: Me };

type LineDraft = { material_id: string; quantity_per_yield: string; waste_percent: string };

export function Planning({ me }: Props) {
  const [products, setProducts] = useState<Product[]>([]);
  const [materials, setMaterials] = useState<Material[]>([]);
  const [productID, setProductID] = useState("");
  const [boms, setBoms] = useState<BOM[]>([]);
  const [selected, setSelected] = useState<BOM | null>(null);
  const [requirements, setRequirements] = useState<BOMRequirement[]>([]);
  const [quantity, setQuantity] = useState("1");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [yieldQty, setYieldQty] = useState("1");
  const [lines, setLines] = useState<LineDraft[]>([{ material_id: "", quantity_per_yield: "", waste_percent: "0" }]);

  const canView = me.permissions.includes("products.view");
  const canCreate = me.permissions.includes("products.create");

  useEffect(() => { void load(); }, []);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [productRes, materialRes] = await Promise.all([
        canView ? opsApi.products() : Promise.resolve(null),
        opsApi.materials().catch(() => null),
      ]);
      setProducts(productRes?.data ?? []);
      setMaterials(materialRes?.data ?? []);
      if (!productID && productRes?.data?.length) {
        setProductID(productRes.data[0].id);
        await loadBOMs(productRes.data[0].id);
      }
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load planning data."); }
    finally { setLoading(false); }
  }

  async function loadBOMs(id: string) {
    if (!id) { setBoms([]); return; }
    try { setBoms((await planningApi.boms(id)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load BOMs."); }
  }

  async function chooseProduct(id: string) {
    setProductID(id); setSelected(null); setRequirements([]); await loadBOMs(id);
  }

  async function createBOM(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const result = await planningApi.createBOM(productID, { yield_quantity: yieldQty, lines });
      setNotice(`BOM revision ${result.data.revision} created.`); setShowForm(false); await loadBOMs(productID); setSelected(result.data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create BOM."); }
    finally { setSaving(false); }
  }

  async function release(bom: BOM) {
    setSaving(true); setError(null);
    try { const result = await planningApi.releaseBOM(bom.id); setSelected(result.data); setNotice(`BOM revision ${bom.revision} released.`); await loadBOMs(productID); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not release BOM."); }
    finally { setSaving(false); }
  }

  async function runRequirements(e: FormEvent) {
    e.preventDefault(); if (!selected) return;
    setSaving(true); setError(null);
    try { const result = await planningApi.requirements(selected.id, quantity); setRequirements(result.data.materials); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not calculate requirements."); }
    finally { setSaving(false); }
  }

  function updateLine(index: number, key: keyof LineDraft, value: string) {
    setLines(lines.map((line, i) => (i === index ? { ...line, [key]: value } : line)));
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="toolbar-filters">
          <label className="inline-label">Product<select value={productID} onChange={(e) => void chooseProduct(e.target.value)}>{products.map((p) => <option key={p.id} value={p.id}>{p.sku} · {p.name}</option>)}</select></label>
        </div>
        {canCreate && productID && <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>{showForm ? "Close" : "New BOM"}</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {showForm && (
        <section className="card">
          <div className="card-head"><div><h3>New bill of materials</h3><p className="muted">Materials required to produce the yield quantity.</p></div></div>
          <form className="stack" onSubmit={createBOM}>
            <div className="form-grid">
              <label>Yield quantity<input value={yieldQty} onChange={(e) => setYieldQty(e.target.value)} required /></label>
            </div>
            <div className="line-editor">
              <div className="line-editor-head"><strong>Components</strong><button className="btn btn-ghost btn-sm" type="button" onClick={() => setLines([...lines, { material_id: "", quantity_per_yield: "", waste_percent: "0" }])}>Add line</button></div>
              {lines.map((line, index) => (
                <div className="line-row" key={index}>
                  <label className="grow">Material<select value={line.material_id} onChange={(e) => updateLine(index, "material_id", e.target.value)} required><option value="">Select</option>{materials.map((m) => <option key={m.id} value={m.id}>{m.code} · {m.name}</option>)}</select></label>
                  <label>Qty per yield<input value={line.quantity_per_yield} onChange={(e) => updateLine(index, "quantity_per_yield", e.target.value)} required /></label>
                  <label>Waste %<input value={line.waste_percent} onChange={(e) => updateLine(index, "waste_percent", e.target.value)} /></label>
                  <button className="btn btn-ghost btn-sm" type="button" onClick={() => setLines(lines.length > 1 ? lines.filter((_, i) => i !== index) : lines)}>Remove</button>
                </div>
              ))}
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save BOM</button></div>
          </form>
        </section>
      )}

      <section className="card">
        <div className="card-head"><div><h3>BOM revisions</h3><p className="muted">{boms.length} revision{boms.length === 1 ? "" : "s"}</p></div></div>
        {loading ? <p className="muted">Loading BOMs…</p> : !productID ? <p className="muted">Create a product first.</p> : boms.length === 0 ? <div className="empty-state"><strong>No BOM yet</strong><p>Define the materials needed for this product.</p></div> : (
          <ul className="compact-list">{boms.map((b) => <li key={b.id}><div><strong>Revision {b.revision}</strong><span className="muted small"> · yield {Number(b.yield_quantity).toLocaleString("en-IN")} · {b.lines?.length ?? 0} components</span></div><div className="row-actions"><span className={`badge ${statusTone(b.status)}`}>{humanize(b.status)}</span>{b.status === "draft" && canCreate && <button className="btn btn-primary btn-sm" onClick={() => void release(b)}>Release</button>}<button className="btn btn-ghost btn-sm" onClick={() => { setSelected(b); setRequirements([]); }}>View</button></div></li>)}</ul>
        )}
      </section>

      {selected && (
        <section className="card">
          <div className="card-head"><div><h3>Revision {selected.revision} · {selected.product_name}</h3><p className="muted">{selected.status} · yield {Number(selected.yield_quantity).toLocaleString("en-IN")}</p></div></div>
          <div className="table-wrap"><table><thead><tr><th>Material</th><th className="num">Qty per yield</th><th>Unit</th><th className="num">Waste %</th></tr></thead>
            <tbody>{(selected.lines ?? []).map((l) => <tr key={l.id}><td><strong>{l.material_name}</strong><span className="muted small"> · {l.material_code}</span></td><td className="num">{Number(l.quantity_per_yield).toLocaleString("en-IN")}</td><td>{l.unit || "—"}</td><td className="num">{Number(l.waste_percent)}%</td></tr>)}</tbody>
          </table></div>
          <form className="inline-form" onSubmit={runRequirements}>
            <label>Production quantity<input value={quantity} onChange={(e) => setQuantity(e.target.value)} required /></label>
            <button className="btn btn-primary" type="submit" disabled={saving}>Calculate requirements</button>
          </form>
          {requirements.length > 0 && (
            <div className="table-wrap"><table><thead><tr><th>Material</th><th className="num">Gross requirement</th><th className="num">Available</th><th className="num">Shortage</th><th className="num">Suggested purchase</th></tr></thead>
              <tbody>{requirements.map((r) => <tr key={r.material_id}><td><strong>{r.material_name}</strong><span className="muted small"> · {r.material_code}</span></td><td className="num">{Number(r.gross_requirement).toLocaleString("en-IN")} {r.unit}</td><td className="num">{Number(r.available).toLocaleString("en-IN")}</td><td className="num">{Number(r.shortage).toLocaleString("en-IN")}</td><td className="num">{Number(r.suggested_purchase).toLocaleString("en-IN")}</td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}
    </div>
  );
}

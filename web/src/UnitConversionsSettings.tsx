import { FormEvent, useEffect, useState } from "react";
import { ApiError, Me, Unit, UnitConversion, opsApi, unitConversionApi } from "./api";

export function UnitConversionsSettings({ me }: { me: Me }) {
  const [units, setUnits] = useState<Unit[]>([]);
  const [conversions, setConversions] = useState<UnitConversion[]>([]);
  const [form, setForm] = useState({ from_unit_id: "", to_unit_id: "", factor: "" });
  const [calc, setCalc] = useState({ from_unit_id: "", to_unit_id: "", quantity: "1", result: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("materials.edit");

  async function load() {
    try {
      const [unitRes, conversionRes] = await Promise.all([opsApi.units(), unitConversionApi.list()]);
      setUnits(unitRes.data); setConversions(conversionRes.data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load unit conversions."); }
  }
  useEffect(() => { void load(); }, []);

  async function save(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await unitConversionApi.save(form);
      setNotice("Conversion saved."); setForm({ ...form, factor: "" }); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the conversion."); }
  }

  async function convert(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      const result = await unitConversionApi.convert(calc.from_unit_id, calc.to_unit_id, calc.quantity);
      const to = units.find((unit) => unit.id === calc.to_unit_id);
      setCalc({ ...calc, result: `${result.data.converted} ${to?.code ?? ""}` });
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "No conversion path found."); }
  }

  async function remove(conversion: UnitConversion) {
    try { await unitConversionApi.remove(conversion.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the conversion."); }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Unit conversions</h4><p className="muted">Convert between kg, rolls, pieces and other units. Direct, inverse and multi-step paths are supported.</p></div><span className="badge badge-info">{conversions.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {conversions.length === 0 ? <p className="muted">No conversion factors configured.</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>From</th><th>To</th><th className="num">Factor</th><th /></tr></thead>
          <tbody>{conversions.map((conversion) => (
            <tr key={conversion.id}><td>{conversion.from_code} · {conversion.from_name}</td>
              <td>{conversion.to_code} · {conversion.to_name}</td><td className="num">{conversion.factor}</td>
              <td>{canManage && <button className="link small" onClick={() => void remove(conversion)}>Delete</button>}</td></tr>
          ))}</tbody>
        </table></div>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={save}>
          <label>From<select value={form.from_unit_id} onChange={(event) => setForm({ ...form, from_unit_id: event.target.value })} required>
            <option value="">Select unit</option>{units.map((unit) => <option key={unit.id} value={unit.id}>{unit.code} · {unit.name}</option>)}
          </select></label>
          <label>To<select value={form.to_unit_id} onChange={(event) => setForm({ ...form, to_unit_id: event.target.value })} required>
            <option value="">Select unit</option>{units.map((unit) => <option key={unit.id} value={unit.id}>{unit.code} · {unit.name}</option>)}
          </select></label>
          <label>Factor<input inputMode="decimal" value={form.factor} onChange={(event) => setForm({ ...form, factor: event.target.value })} placeholder="1 from = N to" required /></label>
          <button className="btn btn-ghost btn-sm" type="submit">Save conversion</button>
        </form>
      )}
      <form className="inline-form" onSubmit={convert}>
        <label>Quantity<input inputMode="decimal" value={calc.quantity} onChange={(event) => setCalc({ ...calc, quantity: event.target.value })} /></label>
        <label>From<select value={calc.from_unit_id} onChange={(event) => setCalc({ ...calc, from_unit_id: event.target.value })} required>
          <option value="">Select unit</option>{units.map((unit) => <option key={unit.id} value={unit.id}>{unit.code}</option>)}
        </select></label>
        <label>To<select value={calc.to_unit_id} onChange={(event) => setCalc({ ...calc, to_unit_id: event.target.value })} required>
          <option value="">Select unit</option>{units.map((unit) => <option key={unit.id} value={unit.id}>{unit.code}</option>)}
        </select></label>
        <button className="btn btn-primary btn-sm" type="submit">Convert</button>
        {calc.result && <strong className="num">{calc.result}</strong>}
      </form>
    </div>
  );
}

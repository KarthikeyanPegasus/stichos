import { FormEvent, useEffect, useState } from "react";
import { ApiError, Contractor, ContractorOutput, ContractorSettlement, Me, contractorApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";

export function Contractors({ me }: { me: Me }) {
  const [contractors, setContractors] = useState<Contractor[]>([]);
  const [outputs, setOutputs] = useState<ContractorOutput[]>([]);
  const [settlements, setSettlements] = useState<ContractorSettlement[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [showContractorForm, setShowContractorForm] = useState(false);

  const canCreate = me.permissions.includes("workforce.create");
  const canEdit = me.permissions.includes("workforce.edit");
  const [contractorForm, setContractorForm] = useState({
    name: "", phone: "", specialty: "", rate_type: "per_piece", rate: "", notes: "",
  });
  const [outputForm, setOutputForm] = useState({
    contractor_id: "", operation: "", output_date: todayISO(), quantity: "",
    rejected_quantity: "0", hours: "0", rate: "", notes: "",
  });
  const [settlementForm, setSettlementForm] = useState({
    contractor_id: "", period_start: addDaysISO(-30), period_end: todayISO(), deductions: "0", notes: "",
  });

  async function load() {
    setError(null);
    try {
      const [contractorRes, outputRes, settlementRes] = await Promise.all([
        contractorApi.list(), contractorApi.outputs(), contractorApi.settlements(),
      ]);
      setContractors(contractorRes.data); setOutputs(outputRes.data); setSettlements(settlementRes.data);
      if (!outputForm.contractor_id && contractorRes.data.length) {
        setOutputForm((form) => ({ ...form, contractor_id: contractorRes.data[0].id }));
        setSettlementForm((form) => ({ ...form, contractor_id: contractorRes.data[0].id }));
      }
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load contractors."); }
  }
  useEffect(() => { void load(); }, []);

  async function createContractor(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      const created = (await contractorApi.create(contractorForm)).data;
      setNotice(`${created.code} · ${created.name} added.`);
      setShowContractorForm(false);
      setContractorForm({ name: "", phone: "", specialty: "", rate_type: "per_piece", rate: "", notes: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the contractor."); }
    finally { setBusy(false); }
  }

  async function createOutput(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      const output = (await contractorApi.createOutput(outputForm)).data;
      setNotice(`Output recorded: ${formatMoney(output.amount)}.`);
      setOutputForm({ ...outputForm, operation: "", quantity: "", rejected_quantity: "0", hours: "0", rate: "", notes: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the output."); }
    finally { setBusy(false); }
  }

  async function approveOutput(output: ContractorOutput) {
    setBusy(true); setError(null);
    try { await contractorApi.approveOutput(output.id); setNotice("Output approved for settlement."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not approve the output."); }
    finally { setBusy(false); }
  }

  async function createSettlement(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      const result = (await contractorApi.createSettlement(settlementForm)).data;
      setNotice(`${result.settlement.settlement_number} created: ${formatMoney(result.settlement.net_amount)} net.`);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the settlement."); }
    finally { setBusy(false); }
  }

  async function act(settlement: ContractorSettlement, action: "approve" | "pay") {
    setBusy(true); setError(null);
    try { await contractorApi.act(settlement.id, action); setNotice(`${settlement.settlement_number} ${action === "pay" ? "paid" : "approved"}.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the settlement."); }
    finally { setBusy(false); }
  }

  return (
    <>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      <section className="card">
        <div className="card-head">
          <div><h3>Contractor teams</h3><p className="muted">Record output from stitching teams and settle approved work by period.</p></div>
          {canCreate && <button className="btn btn-primary" onClick={() => setShowContractorForm((value) => !value)}>{showContractorForm ? "Close" : "New contractor"}</button>}
        </div>
        {showContractorForm && canCreate && (
          <form className="inline-form" onSubmit={createContractor}>
            <label>Team / contractor<input value={contractorForm.name} onChange={(event) => setContractorForm({ ...contractorForm, name: event.target.value })} required /></label>
            <label>Phone<input value={contractorForm.phone} onChange={(event) => setContractorForm({ ...contractorForm, phone: event.target.value })} /></label>
            <label>Specialty<input value={contractorForm.specialty} onChange={(event) => setContractorForm({ ...contractorForm, specialty: event.target.value })} placeholder="Stitching, finishing" /></label>
            <label>Rate type<select value={contractorForm.rate_type} onChange={(event) => setContractorForm({ ...contractorForm, rate_type: event.target.value })}>
              <option value="per_piece">Per piece</option><option value="per_hour">Per hour</option>
              <option value="per_day">Per day</option><option value="fixed">Fixed</option>
            </select></label>
            <label>Rate<input inputMode="decimal" value={contractorForm.rate} onChange={(event) => setContractorForm({ ...contractorForm, rate: event.target.value })} required /></label>
            <button className="btn btn-primary" type="submit" disabled={busy}>Add contractor</button>
          </form>
        )}
        {contractors.length === 0 ? <p className="muted">No contractor teams yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Code</th><th>Team</th><th>Specialty</th><th>Rate</th><th>Status</th></tr></thead>
            <tbody>{contractors.map((contractor) => (
              <tr key={contractor.id}><td>{contractor.code}</td><td>{contractor.name}</td>
                <td>{contractor.specialty ?? "—"}</td>
                <td>{formatMoney(contractor.rate)} / {humanize(contractor.rate_type.replace("per_", ""))}</td>
                <td><span className={`badge ${statusTone(contractor.status)}`}>{humanize(contractor.status)}</span></td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Record contractor output</h3><p className="muted">Output stays pending until approved, then it becomes available for settlement.</p></div></div>
        {contractors.length === 0 ? <p className="muted">Add a contractor first.</p> : (
          <form className="inline-form" onSubmit={createOutput}>
            <label>Contractor<select value={outputForm.contractor_id} onChange={(event) => setOutputForm({ ...outputForm, contractor_id: event.target.value })} required>
              {contractors.map((contractor) => <option key={contractor.id} value={contractor.id}>{contractor.name}</option>)}
            </select></label>
            <label className="grow">Operation<input value={outputForm.operation} onChange={(event) => setOutputForm({ ...outputForm, operation: event.target.value })} placeholder="Side seam stitching" required /></label>
            <label>Date<input type="date" value={outputForm.output_date} onChange={(event) => setOutputForm({ ...outputForm, output_date: event.target.value })} /></label>
            <label>Quantity<input inputMode="decimal" value={outputForm.quantity} onChange={(event) => setOutputForm({ ...outputForm, quantity: event.target.value })} required /></label>
            <label>Rejected<input inputMode="decimal" value={outputForm.rejected_quantity} onChange={(event) => setOutputForm({ ...outputForm, rejected_quantity: event.target.value })} /></label>
            <label>Hours<input inputMode="decimal" value={outputForm.hours} onChange={(event) => setOutputForm({ ...outputForm, hours: event.target.value })} /></label>
            <label>Rate override<input inputMode="decimal" value={outputForm.rate} onChange={(event) => setOutputForm({ ...outputForm, rate: event.target.value })} placeholder="Use contractor rate" /></label>
            <button className="btn btn-primary" type="submit" disabled={busy}>Record output</button>
          </form>
        )}
        {outputs.length > 0 && (
          <div className="table-wrap"><table>
            <thead><tr><th>Date</th><th>Contractor</th><th>Operation</th><th className="num">Qty</th><th className="num">Rejected</th><th className="num">Amount</th><th>Status</th><th /></tr></thead>
            <tbody>{outputs.map((output) => (
              <tr key={output.id}><td>{formatDate(output.output_date)}</td><td>{output.contractor_name}</td>
                <td>{output.operation}</td><td className="num">{Number(output.quantity)}</td>
                <td className="num">{Number(output.rejected_quantity)}</td><td className="num">{formatMoney(output.amount)}</td>
                <td><span className={`badge ${statusTone(output.status)}`}>{humanize(output.status)}</span></td>
                <td>{canEdit && output.status === "pending" && <button className="link small" onClick={() => void approveOutput(output)} disabled={busy}>Approve</button>}</td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Contractor settlements</h3><p className="muted">Settlements aggregate approved output in a period, less deductions.</p></div></div>
        {contractors.length > 0 && canEdit && (
          <form className="inline-form" onSubmit={createSettlement}>
            <label>Contractor<select value={settlementForm.contractor_id} onChange={(event) => setSettlementForm({ ...settlementForm, contractor_id: event.target.value })} required>
              {contractors.map((contractor) => <option key={contractor.id} value={contractor.id}>{contractor.name}</option>)}
            </select></label>
            <label>From<input type="date" value={settlementForm.period_start} onChange={(event) => setSettlementForm({ ...settlementForm, period_start: event.target.value })} required /></label>
            <label>To<input type="date" value={settlementForm.period_end} onChange={(event) => setSettlementForm({ ...settlementForm, period_end: event.target.value })} required /></label>
            <label>Deductions<input inputMode="decimal" value={settlementForm.deductions} onChange={(event) => setSettlementForm({ ...settlementForm, deductions: event.target.value })} /></label>
            <label className="grow">Notes<input value={settlementForm.notes} onChange={(event) => setSettlementForm({ ...settlementForm, notes: event.target.value })} /></label>
            <button className="btn btn-primary" type="submit" disabled={busy}>Create settlement</button>
          </form>
        )}
        {settlements.length === 0 ? <p className="muted">No settlements yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Number</th><th>Contractor</th><th>Period</th><th className="num">Output</th><th className="num">Deductions</th><th className="num">Net</th><th>Status</th><th /></tr></thead>
            <tbody>{settlements.map((settlement) => (
              <tr key={settlement.id}><td>{settlement.settlement_number}</td><td>{settlement.contractor_name}</td>
                <td>{formatDate(settlement.period_start)} – {formatDate(settlement.period_end)}</td>
                <td className="num">{formatMoney(settlement.output_amount)}</td>
                <td className="num">{formatMoney(settlement.deductions)}</td>
                <td className="num">{formatMoney(settlement.net_amount)}</td>
                <td><span className={`badge ${statusTone(settlement.status)}`}>{humanize(settlement.status)}</span></td>
                <td className="row-actions">
                  {canEdit && settlement.status === "draft" && <button className="link small" onClick={() => void act(settlement, "approve")} disabled={busy}>Approve</button>}
                  {canEdit && ["draft", "approved"].includes(settlement.status) && <button className="link small" onClick={() => void act(settlement, "pay")} disabled={busy}>Mark paid</button>}
                </td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>
    </>
  );
}

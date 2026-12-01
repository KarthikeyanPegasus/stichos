import { useEffect, useState } from "react";
import {
  api, billingExtrasApi, Me, opsApi, peopleApi, productionApi, qualityApi, salesApi,
} from "./api";
import { Attachments } from "./Attachments";

type Props = { me: Me };
type EntityOption = { id: string; label: string };

const entityTypes = [
  ["customer", "Customer"],
  ["supplier", "Supplier"],
  ["product", "Product"],
  ["material", "Material"],
  ["purchase_order", "Purchase order"],
  ["goods_receipt", "Goods receipt"],
  ["sales_order", "Sales order"],
  ["quotation", "Quotation"],
  ["delivery", "Delivery"],
  ["sales_invoice", "Invoice"],
  ["work_order", "Work order"],
  ["qc_inspection", "QC inspection"],
  ["machine", "Machine"],
  ["worker", "Worker"],
];

export function Documents({ me }: Props) {
  const [entityType, setEntityType] = useState("customer");
  const [entities, setEntities] = useState<EntityOption[]>([]);
  const [entityID, setEntityID] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => { void loadEntities(entityType); }, [entityType]);

  async function loadEntities(type: string) {
    setLoading(true); setError(null); setEntities([]); setEntityID("");
    try {
      const list = await loaders[type]?.();
      setEntities(list ?? []);
      if (list && list.length > 0) setEntityID(list[0].id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not load records for this entity type.");
    } finally { setLoading(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="toolbar-filters">
          <label className="inline-label">
            Entity type
            <select value={entityType} onChange={(e) => setEntityType(e.target.value)}>
              {entityTypes.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
            </select>
          </label>
          <label className="inline-label">
            Record
            <select value={entityID} onChange={(e) => setEntityID(e.target.value)} disabled={loading || entities.length === 0}>
              {entities.length === 0 ? <option value="">No records</option> : entities.map((entity) => <option key={entity.id} value={entity.id}>{entity.label}</option>)}
            </select>
          </label>
        </div>
      </section>

      {error && <div className="alert alert-error">{error}</div>}

      <section className="card">
        <div className="card-head">
          <div>
            <h3>Documents and attachments</h3>
            <p className="muted">Private tenant-scoped files for any core record: customers, suppliers, products, materials, orders, invoices, work orders, QC, machines and workers.</p>
          </div>
        </div>
        {loading ? <p className="muted">Loading records…</p> : !entityID ? (
          <div className="empty-state">
            <strong>No record selected</strong>
            <p>Create or select a record of this type to upload files.</p>
          </div>
        ) : (
          <Attachments me={me} entityType={entityType} entityId={entityID} />
        )}
      </section>
    </div>
  );
}

const loaders: Record<string, () => Promise<EntityOption[]>> = {
  customer: async () => (await api.customers("?limit=100")).data.map((c) => ({ id: c.id, label: `${c.code} · ${c.name}` })),
  supplier: async () => (await opsApi.suppliers()).data.map((s) => ({ id: s.id, label: `${s.code} · ${s.name}` })),
  product: async () => (await opsApi.products()).data.map((p) => ({ id: p.id, label: `${p.sku} · ${p.name}` })),
  material: async () => (await opsApi.materials()).data.map((m) => ({ id: m.id, label: `${m.code} · ${m.name}` })),
  purchase_order: async () => (await opsApi.purchaseOrders()).data.map((p) => ({ id: p.id, label: `${p.po_number} · ${p.supplier_name}` })),
  goods_receipt: async () => (await opsApi.goodsReceipts()).data.map((g) => ({ id: g.id, label: `${g.grn_number} · ${g.supplier_name}` })),
  sales_order: async () => (await salesApi.orders("?limit=100")).data.map((o) => ({ id: o.id, label: `${o.order_number} · ${o.customer_name}` })),
  quotation: async () => (await billingExtrasApi.quotations()).data.map((q) => ({ id: q.id, label: `${q.quote_number} · ${q.customer_name}` })),
  delivery: async () => (await salesApi.deliveries()).data.map((d) => ({ id: d.id, label: `${d.delivery_number} · ${d.customer_name}` })),
  sales_invoice: async () => (await salesApi.invoices("?limit=100")).data.map((i) => ({ id: i.id, label: `${i.invoice_number} · ${i.customer_name}` })),
  work_order: async () => (await productionApi.workOrders()).data.map((w) => ({ id: w.id, label: `${w.work_order_number} · ${w.description}` })),
  qc_inspection: async () => (await qualityApi.inspections()).data.map((i) => ({ id: i.id, label: `${i.inspection_number} · ${i.result}` })),
  machine: async () => (await peopleApi.machines()).data.map((m) => ({ id: m.id, label: `${m.machine_code} · ${m.name}` })),
  worker: async () => (await peopleApi.workers()).data.map((w) => ({ id: w.id, label: `${w.worker_code} · ${w.name}` })),
};


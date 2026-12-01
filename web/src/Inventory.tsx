import { FormEvent, useEffect, useState } from "react";
import { ApiError, Me, Material, Product, StockBalance, StockCount, Unit, Warehouse, LedgerLine, opsApi, ProductVariant } from "./api";

type InventoryTab = "products" | "materials" | "stock" | "movements" | "counts";
import { formatDate, formatMoney, humanize, statusTone } from "./format";

type Props = { me: Me };

export function Inventory({ me }: Props) {
  const [tab, setTab] = useState<InventoryTab>("products");
  const [units, setUnits] = useState<Unit[]>([]);
  const [products, setProducts] = useState<Product[]>([]);
  const [materials, setMaterials] = useState<Material[]>([]);
  const [warehouses, setWarehouses] = useState<Warehouse[]>([]);
  const [balances, setBalances] = useState<StockBalance[]>([]);
  const [ledger, setLedger] = useState<LedgerLine[]>([]);
  const [counts, setCounts] = useState<StockCount[]>([]);
  const [lowStock, setLowStock] = useState<{ material_id: string; name: string; available: string; reorder_level: string }[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  const canProducts = me.permissions.includes("products.view");
  const canMaterials = me.permissions.includes("materials.view");
  const canInventory = me.permissions.includes("inventory.view");
  const canPost = me.permissions.includes("inventory.post");
  const canCreateProduct = me.permissions.includes("products.create");
  const canCreateMaterial = me.permissions.includes("materials.create");

  const [productForm, setProductForm] = useState({ sku: "", name: "", product_type: "goods", base_unit_id: "", default_sale_rate: "", default_tax_rate: "5" });
  const [materialForm, setMaterialForm] = useState({ code: "", name: "", base_unit_id: "", tracking_mode: "none", reorder_level: "0", reorder_quantity: "0", standard_cost: "0" });
  const [warehouseName, setWarehouseName] = useState("");
  const [movement, setMovement] = useState({
    kind: "receipt", material_id: "", location_id: "", from_location_id: "", to_location_id: "",
    quantity: "", unit_cost: "", lot_number: "", reason_code: "",
  });
  const [showProductForm, setShowProductForm] = useState(false);
  const [showMaterialForm, setShowMaterialForm] = useState(false);
  const [showCountForm, setShowCountForm] = useState(false);
  const [countForm, setCountForm] = useState({ location_id: "", material_id: "", counted_quantity: "" });
  const [selectedProduct, setSelectedProduct] = useState<Product | null>(null);
  const [variants, setVariants] = useState<ProductVariant[]>([]);
  const [variantForm, setVariantForm] = useState({ variant_code: "", size: "", color: "", barcode: "" });

  async function openVariants(product: Product) {
    setSelectedProduct(product); setError(null);
    try { setVariants((await opsApi.productVariants(product.id)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load variants."); }
  }

  async function addVariant(event: React.FormEvent) {
    event.preventDefault(); if (!selectedProduct) return;
    setError(null);
    try {
      await opsApi.createProductVariant(selectedProduct.id, variantForm);
      setVariants((await opsApi.productVariants(selectedProduct.id)).data);
      setVariantForm({ variant_code: "", size: "", color: "", barcode: "" });
      setNotice("Variant saved.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save variant."); }
  }

  async function removeVariant(variant: ProductVariant) {
    if (!selectedProduct) return;
    setError(null);
    try {
      await opsApi.deleteProductVariant(variant.id);
      setVariants((await opsApi.productVariants(selectedProduct.id)).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete variant."); }
  }

  useEffect(() => { void load(); }, []);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const [unitRes, productRes, materialRes, warehouseRes, balanceRes, ledgerRes, countRes, lowRes] = await Promise.all([
        opsApi.units().catch(() => null),
        canProducts ? opsApi.products() : Promise.resolve(null),
        canMaterials ? opsApi.materials() : Promise.resolve(null),
        canInventory ? opsApi.warehouses() : Promise.resolve(null),
        canInventory ? opsApi.balances() : Promise.resolve(null),
        canInventory ? opsApi.ledger() : Promise.resolve(null),
        canInventory ? opsApi.stockCounts() : Promise.resolve(null),
        canInventory ? opsApi.lowStock() : Promise.resolve(null),
      ]);
      const u = unitRes?.data ?? [];
      setUnits(u);
      setProducts(productRes?.data ?? []);
      setMaterials(materialRes?.data ?? []);
      setWarehouses(warehouseRes?.data ?? []);
      setBalances(balanceRes?.data ?? []);
      setLedger(ledgerRes?.data ?? []);
      setCounts(countRes?.data ?? []);
      setLowStock(lowRes?.data ?? []);
      const kg = u.find((x) => x.code === "KG")?.id ?? u[0]?.id ?? "";
      if (!materialForm.base_unit_id && kg) setMaterialForm((p) => ({ ...p, base_unit_id: kg }));
      const pcs = u.find((x) => x.code === "PCS")?.id ?? u[0]?.id ?? "";
      if (!productForm.base_unit_id && pcs) setProductForm((p) => ({ ...p, base_unit_id: pcs }));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load inventory.");
    } finally {
      setLoading(false);
    }
  }

  async function createProduct(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await opsApi.createProduct({ ...productForm, default_sale_rate: productForm.default_sale_rate || undefined });
      setNotice("Product created."); setShowProductForm(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create product."); }
    finally { setSaving(false); }
  }

  async function createMaterial(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await opsApi.createMaterial({ ...materialForm });
      setNotice("Material created."); setShowMaterialForm(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create material."); }
    finally { setSaving(false); }
  }

  async function createWarehouse(e: FormEvent) {
    e.preventDefault(); if (!warehouseName.trim()) return; setSaving(true); setError(null);
    try {
      await opsApi.createWarehouse({ name: warehouseName.trim() });
      setWarehouseName(""); setNotice("Warehouse created."); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create warehouse."); }
    finally { setSaving(false); }
  }

  async function submitMovement(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const base = { material_id: movement.material_id, quantity: movement.quantity, unit_cost: movement.unit_cost || undefined, lot_number: movement.lot_number || undefined, reason_code: movement.reason_code || undefined };
      if (movement.kind === "receipt") await opsApi.receipt({ ...base, location_id: movement.location_id });
      else if (movement.kind === "issue") await opsApi.issue({ ...base, location_id: movement.location_id });
      else if (movement.kind === "transfer") await opsApi.transfer({ ...base, from_location_id: movement.from_location_id, to_location_id: movement.to_location_id });
      else await opsApi.adjust({ ...base, location_id: movement.location_id });
      setNotice(`${humanize(movement.kind)} posted.`);
      setMovement({ ...movement, quantity: "", unit_cost: "", lot_number: "", reason_code: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not post stock movement."); }
    finally { setSaving(false); }
  }

  async function createCount(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await opsApi.createStockCount({ location_id: countForm.location_id, lines: [{ material_id: countForm.material_id, counted_quantity: countForm.counted_quantity }] });
      setNotice("Stock count created."); setShowCountForm(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create stock count."); }
    finally { setSaving(false); }
  }

  async function countAction(count: StockCount, action: "submit" | "approve" | "post") {
    setSaving(true); setError(null);
    try { await opsApi.stockCountAction(count.id, action); setNotice(`Count ${count.count_number} ${action}ed.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update stock count."); }
    finally { setSaving(false); }
  }

  const tabs: { key: InventoryTab; label: string; show: boolean }[] = [
    { key: "products", label: "Products", show: canProducts },
    { key: "materials", label: "Materials", show: canMaterials },
    { key: "stock", label: "Stock", show: canInventory },
    { key: "movements", label: "Movements", show: canInventory },
    { key: "counts", label: "Stock counts", show: canInventory },
  ];

  const selectedMaterial = materials.find((m) => m.id === movement.material_id);
  const trackingLot = selectedMaterial?.tracking_mode === "lot";

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          {tabs.filter((t) => t.show).map((t) => (
            <button key={t.key} className={tab === t.key ? "active" : ""} onClick={() => setTab(t.key)}>{t.label}</button>
          ))}
        </div>
        {tab === "products" && canCreateProduct && <button className="btn btn-primary" onClick={() => setShowProductForm((v) => !v)}>{showProductForm ? "Close" : "New product"}</button>}
        {tab === "materials" && canCreateMaterial && <button className="btn btn-primary" onClick={() => setShowMaterialForm((v) => !v)}>{showMaterialForm ? "Close" : "New material"}</button>}
        {tab === "counts" && canPost && <button className="btn btn-primary" onClick={() => setShowCountForm((v) => !v)}>{showCountForm ? "Close" : "New stock count"}</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {tab === "products" && showProductForm && (
        <section className="card">
          <div className="card-head"><div><h3>New product</h3><p className="muted">Sellable goods or services used on orders and invoices.</p></div></div>
          <form className="stack" onSubmit={createProduct}>
            <div className="form-grid">
              <label>SKU *<input value={productForm.sku} onChange={(e) => setProductForm({ ...productForm, sku: e.target.value.toUpperCase() })} required /></label>
              <label>Name *<input value={productForm.name} onChange={(e) => setProductForm({ ...productForm, name: e.target.value })} required /></label>
              <label>Type<select value={productForm.product_type} onChange={(e) => setProductForm({ ...productForm, product_type: e.target.value })}><option value="goods">Goods</option><option value="service">Service</option></select></label>
              <label>Unit<select value={productForm.base_unit_id} onChange={(e) => setProductForm({ ...productForm, base_unit_id: e.target.value })}>{units.map((u) => <option key={u.id} value={u.id}>{u.code} · {u.name}</option>)}</select></label>
              <label>Default rate<input inputMode="decimal" value={productForm.default_sale_rate} onChange={(e) => setProductForm({ ...productForm, default_sale_rate: e.target.value })} /></label>
              <label>Tax %<input inputMode="decimal" value={productForm.default_tax_rate} onChange={(e) => setProductForm({ ...productForm, default_tax_rate: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save product</button><button className="btn btn-ghost" type="button" onClick={() => setShowProductForm(false)}>Cancel</button></div>
          </form>
        </section>
      )}

      {tab === "materials" && showMaterialForm && (
        <section className="card">
          <div className="card-head"><div><h3>New material</h3><p className="muted">Raw materials and consumables tracked in the stock ledger.</p></div></div>
          <form className="stack" onSubmit={createMaterial}>
            <div className="form-grid">
              <label>Code *<input value={materialForm.code} onChange={(e) => setMaterialForm({ ...materialForm, code: e.target.value.toUpperCase() })} required /></label>
              <label>Name *<input value={materialForm.name} onChange={(e) => setMaterialForm({ ...materialForm, name: e.target.value })} required /></label>
              <label>Base unit<select value={materialForm.base_unit_id} onChange={(e) => setMaterialForm({ ...materialForm, base_unit_id: e.target.value })}>{units.map((u) => <option key={u.id} value={u.id}>{u.code} · {u.name}</option>)}</select></label>
              <label>Tracking<select value={materialForm.tracking_mode} onChange={(e) => setMaterialForm({ ...materialForm, tracking_mode: e.target.value })}><option value="none">None</option><option value="lot">Lot / batch</option></select></label>
              <label>Reorder level<input inputMode="decimal" value={materialForm.reorder_level} onChange={(e) => setMaterialForm({ ...materialForm, reorder_level: e.target.value })} /></label>
              <label>Reorder quantity<input inputMode="decimal" value={materialForm.reorder_quantity} onChange={(e) => setMaterialForm({ ...materialForm, reorder_quantity: e.target.value })} /></label>
              <label>Standard cost<input inputMode="decimal" value={materialForm.standard_cost} onChange={(e) => setMaterialForm({ ...materialForm, standard_cost: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save material</button><button className="btn btn-ghost" type="button" onClick={() => setShowMaterialForm(false)}>Cancel</button></div>
          </form>
        </section>
      )}

      {tab === "products" && (
        <section className="card">
          <div className="card-head"><div><h3>Product catalogue</h3><p className="muted">{products.length} product{products.length === 1 ? "" : "s"}</p></div></div>
          {loading ? <p className="muted">Loading products…</p> : products.length === 0 ? (
            <div className="empty-state"><strong>No products yet</strong><p>Add sellable goods or services to use on orders and invoices.</p></div>
          ) : (
            <div className="table-wrap"><table><thead><tr><th>SKU</th><th>Product</th><th>Type</th><th>Unit</th><th className="num">Default rate</th><th className="num">Tax</th><th>Status</th><th /></tr></thead>
              <tbody>{products.map((p) => <tr key={p.id}><td className="mono">{p.sku}</td><td><strong>{p.name}</strong></td><td>{humanize(p.product_type)}</td><td>{units.find((u) => u.id === p.base_unit_id)?.code ?? "—"}</td><td className="num">{p.default_sale_rate ? formatMoney(p.default_sale_rate) : "—"}</td><td className="num">{Number(p.default_tax_rate)}%</td><td><span className={`badge ${statusTone(p.status)}`}>{p.status}</span></td><td className="row-actions"><button className="link" onClick={() => void openVariants(p)}>Variants</button></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {selectedProduct && (
        <section className="card">
          <div className="card-head"><div><h3>Variants · {selectedProduct.name}</h3><p className="muted">Size, colour and custom attributes; duplicate combinations are rejected.</p></div><button className="btn btn-ghost btn-sm" onClick={() => setSelectedProduct(null)}>Close</button></div>
          <form className="inline-form" onSubmit={addVariant}>
            <label>Variant code<input value={variantForm.variant_code} onChange={(e) => setVariantForm({ ...variantForm, variant_code: e.target.value.toUpperCase() })} required /></label>
            <label>Size<input value={variantForm.size} onChange={(e) => setVariantForm({ ...variantForm, size: e.target.value })} /></label>
            <label>Colour<input value={variantForm.color} onChange={(e) => setVariantForm({ ...variantForm, color: e.target.value })} /></label>
            <label>Barcode<input value={variantForm.barcode} onChange={(e) => setVariantForm({ ...variantForm, barcode: e.target.value })} /></label>
            <button className="btn btn-primary" type="submit">Add variant</button>
          </form>
          {variants.length === 0 ? <p className="muted">No variants configured.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Code</th><th>Size</th><th>Colour</th><th>Attributes</th><th>Barcode</th><th>Status</th><th /></tr></thead>
              <tbody>{variants.map((variant) => <tr key={variant.id}><td className="mono">{variant.variant_code}</td><td>{variant.size ?? "—"}</td><td>{variant.color ?? "—"}</td><td className="small">{Object.entries(variant.attributes).map(([key, value]) => `${key}: ${String(value)}`).join(", ") || "—"}</td><td className="mono">{variant.barcode ?? "—"}</td><td><span className={`badge ${statusTone(variant.status)}`}>{variant.status}</span></td><td className="row-actions"><button className="link" onClick={() => void removeVariant(variant)}>Delete</button></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "materials" && (
        <section className="card">
          <div className="card-head"><div><h3>Material catalogue</h3><p className="muted">{materials.length} material{materials.length === 1 ? "" : "s"}</p></div></div>
          {loading ? <p className="muted">Loading materials…</p> : materials.length === 0 ? (
            <div className="empty-state"><strong>No materials yet</strong><p>Add yarn, fabric, packaging or consumables to track stock.</p></div>
          ) : (
            <div className="table-wrap"><table><thead><tr><th>Code</th><th>Material</th><th>Unit</th><th>Tracking</th><th className="num">Reorder level</th><th className="num">Standard cost</th><th>Status</th></tr></thead>
              <tbody>{materials.map((m) => <tr key={m.id}><td className="mono">{m.code}</td><td><strong>{m.name}</strong></td><td>{units.find((u) => u.id === m.base_unit_id)?.code ?? "—"}</td><td>{humanize(m.tracking_mode)}</td><td className="num">{Number(m.reorder_level)}</td><td className="num">{formatMoney(m.standard_cost)}</td><td><span className={`badge ${statusTone(m.status)}`}>{m.status}</span></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "stock" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Warehouses</h3><p className="muted">Stock is held per warehouse; transfers move quantities between them.</p></div></div>
            <div className="location-list">{warehouses.map((w) => <li key={w.id}><div><strong>{w.name}</strong><span className="muted small">{w.code}</span></div></li>)}</div>
            <form className="inline-form" onSubmit={createWarehouse}>
              <label className="grow">New warehouse<input value={warehouseName} onChange={(e) => setWarehouseName(e.target.value)} placeholder="Finishing Store" required /></label>
              <button className="btn btn-primary" type="submit" disabled={saving}>Add warehouse</button>
            </form>
          </section>
          {lowStock.length > 0 && <div className="alert alert-warning"><strong>Low stock:</strong> {lowStock.map((l) => `${l.name} (${Number(l.available).toLocaleString("en-IN")} available)`).join(", ")}</div>}
          <section className="card">
            <div className="card-head"><div><h3>Stock balances</h3><p className="muted">{balances.length} balance row{balances.length === 1 ? "" : "s"}</p></div></div>
            {balances.length === 0 ? <div className="empty-state"><strong>No stock yet</strong><p>Record a receipt from the Movements tab to add stock.</p></div> : (
              <div className="table-wrap"><table><thead><tr><th>Material</th><th>Warehouse</th><th className="num">On hand</th><th className="num">Reserved</th><th className="num">Available</th><th className="num">Reorder</th></tr></thead>
                <tbody>{balances.map((b) => <tr key={b.material_id + b.location_id + b.lot_id}><td><strong>{b.material_name}</strong><span className="muted small"> · {b.material_code}</span></td><td>{b.warehouse || "—"}</td><td className="num">{Number(b.on_hand).toLocaleString("en-IN")} {b.unit}</td><td className="num">{Number(b.reserved).toLocaleString("en-IN")}</td><td className="num"><strong>{Number(b.available).toLocaleString("en-IN")}</strong></td><td className="num">{Number(b.reorder_level).toLocaleString("en-IN")}</td></tr>)}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "movements" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Post stock movement</h3><p className="muted">Every movement is written to the immutable ledger and updates balances atomically.</p></div></div>
            <form className="stack" onSubmit={submitMovement}>
              <div className="form-grid">
                <label>Movement<select value={movement.kind} onChange={(e) => setMovement({ ...movement, kind: e.target.value })}><option value="receipt">Receipt</option><option value="issue">Issue</option><option value="transfer">Transfer</option><option value="adjustment">Adjustment</option></select></label>
                <label>Material<select value={movement.material_id} onChange={(e) => setMovement({ ...movement, material_id: e.target.value })} required><option value="">Select material</option>{materials.map((m) => <option key={m.id} value={m.id}>{m.code} · {m.name}</option>)}</select></label>
                {(movement.kind === "receipt" || movement.kind === "issue" || movement.kind === "adjustment") && (
                  <label>{movement.kind === "adjustment" ? "Adjustment warehouse" : "Warehouse"}<select value={movement.location_id} onChange={(e) => setMovement({ ...movement, location_id: e.target.value })} required><option value="">Select warehouse</option>{warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></label>
                )}
                {movement.kind === "transfer" && (
                  <>
                    <label>From warehouse<select value={movement.from_location_id} onChange={(e) => setMovement({ ...movement, from_location_id: e.target.value })} required><option value="">Select</option>{warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></label>
                    <label>To warehouse<select value={movement.to_location_id} onChange={(e) => setMovement({ ...movement, to_location_id: e.target.value })} required><option value="">Select</option>{warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></label>
                  </>
                )}
                <label>Quantity {movement.kind === "adjustment" && "(negative to reduce)"}<input value={movement.quantity} onChange={(e) => setMovement({ ...movement, quantity: e.target.value })} required /></label>
                {movement.kind === "receipt" && <label>Unit cost<input inputMode="decimal" value={movement.unit_cost} onChange={(e) => setMovement({ ...movement, unit_cost: e.target.value })} /></label>}
                {trackingLot && <label>Lot number<input value={movement.lot_number} onChange={(e) => setMovement({ ...movement, lot_number: e.target.value })} required /></label>}
                {movement.kind === "adjustment" && <label>Reason<input value={movement.reason_code} onChange={(e) => setMovement({ ...movement, reason_code: e.target.value })} placeholder="damage, count correction…" required /></label>}
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Post movement</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Stock ledger</h3><p className="muted">Most recent 300 movements</p></div></div>
            {ledger.length === 0 ? <p className="muted">No movements recorded.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Txn</th><th>Date</th><th>Type</th><th>Material</th><th className="num">Quantity</th><th>From</th><th>To</th></tr></thead>
                <tbody>{ledger.map((l) => <tr key={l.transaction_id + l.material_id + l.transaction_date}><td className="mono">{l.transaction_number}</td><td>{formatDate(l.transaction_date)}</td><td>{humanize(l.transaction_type)}</td><td>{l.material_name}</td><td className="num">{Number(l.quantity).toLocaleString("en-IN")} {l.unit}</td><td>{l.from_location || "—"}</td><td>{l.to_location || "—"}</td></tr>)}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "counts" && (
        <>
          {showCountForm && (
            <section className="card">
              <div className="card-head"><div><h3>New stock count</h3><p className="muted">Create a count, then submit, approve and post the variance.</p></div></div>
              <form className="stack" onSubmit={createCount}>
                <div className="form-grid">
                  <label>Warehouse<select value={countForm.location_id} onChange={(e) => setCountForm({ ...countForm, location_id: e.target.value })} required><option value="">Select</option>{warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></label>
                  <label>Material<select value={countForm.material_id} onChange={(e) => setCountForm({ ...countForm, material_id: e.target.value })} required><option value="">Select</option>{materials.map((m) => <option key={m.id} value={m.id}>{m.code} · {m.name}</option>)}</select></label>
                  <label>Counted quantity<input inputMode="decimal" value={countForm.counted_quantity} onChange={(e) => setCountForm({ ...countForm, counted_quantity: e.target.value })} required /></label>
                </div>
                <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Create count</button></div>
              </form>
            </section>
          )}
          <section className="card">
            <div className="card-head"><div><h3>Stock counts</h3><p className="muted">{counts.length} count{counts.length === 1 ? "" : "s"}</p></div></div>
            {counts.length === 0 ? <p className="muted">No stock counts yet.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Count</th><th>Warehouse</th><th>Status</th><th>Created</th><th /></tr></thead>
                <tbody>{counts.map((c) => <tr key={c.id}><td className="mono">{c.count_number}</td><td>{warehouses.find((w) => w.id === c.location_id)?.name ?? c.location_id}</td><td><span className={`badge ${statusTone(c.status)}`}>{humanize(c.status)}</span></td><td>{formatDate(c.created_at.slice(0, 10))}</td><td className="row-actions">
                  {c.status === "draft" && <button className="btn btn-ghost btn-sm" onClick={() => void countAction(c, "submit")}>Submit</button>}
                  {c.status === "submitted" && <button className="btn btn-primary btn-sm" onClick={() => void countAction(c, "approve")}>Approve</button>}
                  {c.status === "approved" && <button className="btn btn-primary btn-sm" onClick={() => void countAction(c, "post")}>Post</button>}
                </td></tr>)}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}
    </div>
  );
}

import { FormEvent, useEffect, useState } from "react";
import { PageLoading, PageError, PageEmpty } from "./PageState";
import { LotExpiry } from "./LotExpiry";
import { CycleCountSchedule, cycleCountApi, StockCountDetail } from "./api";
import { BinStock } from "./BinStock";
import { ApiError, filesApi, Me, Material, Product, StockBalance, StockCount, Unit, Warehouse, LedgerLine, opsApi, ProductVariant } from "./api";

type InventoryTab = "products" | "materials" | "stock" | "movements" | "counts" | "lots";
import { formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";

type Props = { me: Me; focusItem?: { type: string; id: string }; onFocusHandled?: () => void };

export function Inventory({ me, focusItem, onFocusHandled }: Props) {
  const [tab, setTab] = useState<InventoryTab>("products");
  const [units, setUnits] = useState<Unit[]>([]);
  const [products, setProducts] = useState<Product[]>([]);
  const [materials, setMaterials] = useState<Material[]>([]);
  const [cycleSchedules, setCycleSchedules] = useState<CycleCountSchedule[]>([]);
  const [showCycleForm, setShowCycleForm] = useState(false);
  const [cycleForm, setCycleForm] = useState({ name: "", location_id: "", frequency: "weekly", next_due: todayISO(), active: true });
  const [countEditor, setCountEditor] = useState<StockCountDetail | null>(null);
  const [binWarehouse, setBinWarehouse] = useState<Warehouse | null>(null);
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

  const [productForm, setProductForm] = useState({ sku: "", name: "", product_type: "goods", base_unit_id: "", default_sale_rate: "", default_tax_rate: "5", image_attachment_id: "", stock_status: "made_to_order", lead_time_days: "" });
  const [materialForm, setMaterialForm] = useState({ code: "", name: "", base_unit_id: "", tracking_mode: "none", reorder_level: "0", reorder_quantity: "0", standard_cost: "0" });
  const [warehouseName, setWarehouseName] = useState("");
  const [movement, setMovement] = useState({
    kind: "receipt", material_id: "", location_id: "", from_location_id: "", to_location_id: "",
    quantity: "", unit_cost: "", lot_number: "", reason_code: "",
  });
  const [showProductForm, setShowProductForm] = useState(false);
  const [showMaterialForm, setShowMaterialForm] = useState(false);
  const [showCountForm, setShowCountForm] = useState(false);
  const [showScan, setShowScan] = useState(false);
  const [scanForm, setScanForm] = useState({ barcode: "", quantity: "", location_id: "", notes: "" });
  const [countForm, setCountForm] = useState({ location_id: "", material_id: "", counted_quantity: "" });
  const [selectedProduct, setSelectedProduct] = useState<Product | null>(null);
  const [focusMaterialID, setFocusMaterialID] = useState<string | null>(null);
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

  useEffect(() => {
    if (!focusItem) return;
    let active = true;
    async function focus() {
      try {
        if (focusItem?.type === "product") {
          setTab("products");
          const result = await opsApi.product(focusItem.id);
          if (active) await openVariants(result.data);
        } else if (focusItem?.type === "material") {
          setTab("materials");
          setFocusMaterialID(focusItem.id);
        }
      } catch (err) {
        if (active) setError(err instanceof ApiError ? err.message : "Could not open the record.");
      } finally {
        if (active) onFocusHandled?.();
      }
    }
    void focus();
    return () => { active = false; };
  }, [focusItem]);

  useEffect(() => {
    if (!focusMaterialID || tab !== "materials" || materials.length === 0) return;
    document.getElementById(`material-row-${focusMaterialID}`)?.scrollIntoView({ block: "center", behavior: "smooth" });
  }, [focusMaterialID, tab, materials.length]);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const [unitRes, productRes, materialRes, warehouseRes, scheduleRes, balanceRes, ledgerRes, countRes, lowRes] = await Promise.all([
        opsApi.units().catch(() => null),
        canProducts ? opsApi.products() : Promise.resolve(null),
        canMaterials ? opsApi.materials() : Promise.resolve(null),
        canInventory ? opsApi.warehouses() : Promise.resolve(null),
        canInventory ? cycleCountApi.schedules() : Promise.resolve(null),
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
      setCycleSchedules(scheduleRes?.data ?? []);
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
      await opsApi.createProduct({
        ...productForm,
        default_sale_rate: productForm.default_sale_rate || undefined,
        image_attachment_id: productForm.image_attachment_id || undefined,
        lead_time_days: productForm.lead_time_days || undefined,
      });
      setNotice("Product created."); setShowProductForm(false);
      setProductForm({ sku: "", name: "", product_type: "goods", base_unit_id: productForm.base_unit_id, default_sale_rate: "", default_tax_rate: "5", image_attachment_id: "", stock_status: "made_to_order", lead_time_days: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create product."); }
    finally { setSaving(false); }
  }

  async function uploadProductImage(file: File) {
    setSaving(true); setError(null);
    try {
      const uploaded = await filesApi.upload("product", me.active_tenant?.id ?? "", file);
      setProductForm((current) => ({ ...current, image_attachment_id: uploaded.data.id }));
      setNotice("Product image attached.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not upload the product image."); }
    finally { setSaving(false); }
  }

  function chooseExistingProductImage(product: Product) {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = "image/*";
    input.onchange = async () => {
      const file = input.files?.[0];
      if (!file) return;
      setSaving(true); setError(null);
      try {
        const uploaded = await filesApi.upload("product", me.active_tenant?.id ?? "", file);
        await opsApi.updateProduct(product.id, {
          sku: product.sku,
          name: product.name,
          category_id: product.category_id ?? "",
          product_type: product.product_type,
          description: product.description ?? "",
          base_unit_id: product.base_unit_id ?? "",
          status: product.status,
          default_sale_rate: product.default_sale_rate ?? "",
          default_tax_rate: product.default_tax_rate,
          image_attachment_id: uploaded.data.id,
          stock_status: product.stock_status || "made_to_order",
          lead_time_days: product.lead_time_days ? String(product.lead_time_days) : "",
        });
        setNotice("Product image updated.");
        await load();
      } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not attach the product image."); }
      finally { setSaving(false); }
    };
    input.click();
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

  async function createCycleSchedule(event: FormEvent) {
    event.preventDefault(); setSaving(true); setError(null);
    try {
      await cycleCountApi.saveSchedule(cycleForm);
      setCycleForm({ ...cycleForm, name: "" });
      setShowCycleForm(false);
      setNotice("Cycle-count schedule saved.");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the schedule.");
    } finally { setSaving(false); }
  }

  async function startCycle(schedule: CycleCountSchedule) {
    setSaving(true); setError(null);
    try {
      const result = await cycleCountApi.start(schedule.id);
      setNotice(`Count ${result.data.count_number} started.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not start the count.");
    } finally { setSaving(false); }
  }

  async function openCountEditor(count: StockCount) {
    setError(null);
    try { setCountEditor((await cycleCountApi.count(count.id)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load count lines."); }
  }

  async function saveCountLines(event: FormEvent) {
    event.preventDefault();
    if (!countEditor) return;
    setSaving(true); setError(null);
    try {
      await cycleCountApi.updateLines(countEditor.id, countEditor.lines.map((line) => ({
        id: line.id, counted_quantity: line.counted_quantity, notes: line.notes,
      })));
      setCountEditor(null);
      setNotice("Count quantities saved.");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save count lines.");
    } finally { setSaving(false); }
  }

  async function decideVariance(count: StockCount, decision: "approve" | "reject") {
    setSaving(true); setError(null);
    try {
      await cycleCountApi.decide(count.id, decision);
      setNotice(`Variance ${decision}d.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not decide the variance.");
    } finally { setSaving(false); }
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
    { key: "lots", label: "Lots & expiry", show: canInventory },
  ];

  const selectedMaterial = materials.find((m) => m.id === movement.material_id);
  const trackingLot = selectedMaterial?.tracking_mode === "lot";

  async function submitScan(event: FormEvent) {
    event.preventDefault();
    setSaving(true); setError(null); setNotice(null);
    try {
      const result = await opsApi.scanIssue(scanForm);
      setNotice(`${result.data.quantity} of ${result.data.material_name} issued (${result.data.transaction_number}).`);
      setScanForm({ barcode: "", quantity: "", location_id: "", notes: "" });
      setShowScan(false);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not issue stock.");
    } finally { setSaving(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          {tabs.filter((t) => t.show).map((t) => (
            <button key={t.key} className={tab === t.key ? "active" : ""} onClick={() => { setTab(t.key); setFocusMaterialID(null); }}>{t.label}</button>
          ))}
        </div>
        {tab === "products" && canCreateProduct && <button className="btn btn-primary" onClick={() => setShowProductForm((v) => !v)}>{showProductForm ? "Close" : "New product"}</button>}
        {tab === "materials" && canCreateMaterial && <button className="btn btn-primary" onClick={() => setShowMaterialForm((v) => !v)}>{showMaterialForm ? "Close" : "New material"}</button>}
        {canPost && <button className="btn btn-ghost" onClick={() => setShowScan(true)}>Scan issue</button>}
        {tab === "counts" && canPost && <button className="btn btn-primary" onClick={() => setShowCountForm((v) => !v)}>{showCountForm ? "Close" : "New stock count"}</button>}
      </section>

      {error && <PageError message={error} />}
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
              <label>Availability
                <select value={productForm.stock_status} onChange={(e) => setProductForm({ ...productForm, stock_status: e.target.value })}>
                  <option value="in_stock">In stock</option>
                  <option value="made_to_order">Made to order</option>
                  <option value="out_of_stock">Out of stock</option>
                </select>
              </label>
              <label>Lead time (days)<input inputMode="numeric" value={productForm.lead_time_days} onChange={(e) => setProductForm({ ...productForm, lead_time_days: e.target.value })} placeholder="Storefront default" /></label>
              <label className="span-2">Product image
                <input type="file" accept="image/*" disabled={saving} onChange={(e) => { const file = e.target.files?.[0]; if (file) void uploadProductImage(file); }} />
              </label>
            </div>
            {productForm.image_attachment_id && (
              <div className="product-image-preview">
                <img src={`/api/v1/attachments/${productForm.image_attachment_id}/download`} alt="Product preview" />
                <button type="button" className="link" onClick={() => setProductForm({ ...productForm, image_attachment_id: "" })}>Remove image</button>
              </div>
            )}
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
          {loading ? <PageLoading label="Loading products…" /> : products.length === 0 ? (
            <PageEmpty title="No products yet" description="Add sellable goods or services to use on orders and invoices." />
          ) : (
            <div className="table-wrap"><table><thead><tr><th>SKU</th><th>Product</th><th>Type</th><th>Unit</th><th className="num">Default rate</th><th className="num">Tax</th><th>Status</th><th /></tr></thead>
              <tbody>{products.map((p) => <tr key={p.id}>
                <td className="mono">{p.sku}</td>
                <td><div className="product-cell">{p.image_attachment_id ? <img className="product-thumb" src={`/api/v1/attachments/${p.image_attachment_id}/download`} alt="" /> : <span className="product-thumb placeholder">{p.name.slice(0, 1)}</span>}<strong>{p.name}</strong></div></td>
                <td>{humanize(p.product_type)}</td>
                <td>{units.find((u) => u.id === p.base_unit_id)?.code ?? "—"}</td>
                <td className="num">{p.default_sale_rate ? formatMoney(p.default_sale_rate) : "—"}</td>
                <td className="num">{Number(p.default_tax_rate)}%</td>
                <td><span className={`badge ${statusTone(p.status)}`}>{p.status}</span></td><td><a className="link small" href={opsApi.labelURL("product", [p.id])}>Label</a></td>
                <td className="row-actions"><button className="link" onClick={() => chooseExistingProductImage(p)}>Image</button><button className="link" onClick={() => void openVariants(p)}>Variants</button></td>
              </tr>)}</tbody>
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
          {loading ? <PageLoading label="Loading materials…" /> : materials.length === 0 ? (
            <PageEmpty title="No materials yet" description="Add yarn, fabric, packaging or consumables to track stock." />
          ) : (
            <div className="table-wrap"><table><thead><tr><th>Code</th><th>Material</th><th>Unit</th><th>Tracking</th><th className="num">Reorder level</th><th className="num">Standard cost</th><th>Status</th></tr></thead>
              <tbody>{materials.map((m) => <tr key={m.id} id={`material-row-${m.id}`} className={focusMaterialID === m.id ? "is-focused" : undefined}><td className="mono">{m.code}</td><td><strong>{m.name}</strong></td><td>{units.find((u) => u.id === m.base_unit_id)?.code ?? "—"}</td><td>{humanize(m.tracking_mode)}</td><td className="num">{Number(m.reorder_level)}</td><td className="num">{formatMoney(m.standard_cost)}</td><td><span className={`badge ${statusTone(m.status)}`}>{m.status}</span></td><td><a className="link small" href={opsApi.labelURL("material", [m.id])}>Label</a></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "stock" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Warehouses</h3><p className="muted">Stock is held per warehouse; transfers move quantities between them.</p></div></div>
            <div className="location-list">{warehouses.map((w) => <li key={w.id}><div><strong>{w.name}</strong><span className="muted small">{w.code}</span></div><button className="link small" onClick={() => setBinWarehouse(w)}>Bins & put-away</button></li>)}</div>
            <form className="inline-form" onSubmit={createWarehouse}>
              <label className="grow">New warehouse<input value={warehouseName} onChange={(e) => setWarehouseName(e.target.value)} placeholder="Finishing Store" required /></label>
              <button className="btn btn-primary" type="submit" disabled={saving}>Add warehouse</button>
            </form>
          </section>
          {lowStock.length > 0 && <div className="alert alert-warning"><strong>Low stock:</strong> {lowStock.map((l) => `${l.name} (${Number(l.available).toLocaleString("en-IN")} available)`).join(", ")}</div>}
          <section className="card">
            <div className="card-head"><div><h3>Stock balances</h3><p className="muted">{balances.length} balance row{balances.length === 1 ? "" : "s"}</p></div></div>
            {balances.length === 0 ? <PageEmpty title="No stock yet" description="Record a receipt from the Movements tab to add stock." /> : (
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

      {tab === "lots" && <LotExpiry me={me} materials={materials} warehouses={warehouses} />}

      {tab === "counts" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Cycle-count schedules</h3><p className="muted">Start recurring counts by warehouse. Counts snapshot expected quantities and update the next due date.</p></div>
              {canPost && <button className="btn btn-primary btn-sm" onClick={() => setShowCycleForm((value) => !value)}>{showCycleForm ? "Close" : "New schedule"}</button>}
            </div>
            {showCycleForm && (
              <form className="inline-form" onSubmit={createCycleSchedule}>
                <label>Name<input value={cycleForm.name} onChange={(event) => setCycleForm({ ...cycleForm, name: event.target.value })} required /></label>
                <label>Warehouse<select value={cycleForm.location_id} onChange={(event) => setCycleForm({ ...cycleForm, location_id: event.target.value })} required>
                  <option value="">Select warehouse</option>
                  {warehouses.map((warehouse) => <option key={warehouse.id} value={warehouse.id}>{warehouse.name}</option>)}
                </select></label>
                <label>Frequency<select value={cycleForm.frequency} onChange={(event) => setCycleForm({ ...cycleForm, frequency: event.target.value })}>
                  <option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option>
                </select></label>
                <label>Next due<input type="date" value={cycleForm.next_due} onChange={(event) => setCycleForm({ ...cycleForm, next_due: event.target.value })} required /></label>
                <button className="btn btn-ghost btn-sm" type="submit" disabled={saving}>Save schedule</button>
              </form>
            )}
            {cycleSchedules.length === 0 ? <p className="muted">No cycle-count schedules.</p> : (
              <ul className="compact-list">{cycleSchedules.map((schedule) => (
                <li key={schedule.id}>
                  <div>
                    <strong>{schedule.name}</strong>
                    <span className={`badge ${schedule.due ? "badge-warning" : "badge-neutral"}`}>{schedule.due ? "Due" : schedule.active ? "Scheduled" : "Inactive"}</span>
                    <span className="muted small"> · {schedule.location_name} · {schedule.frequency} · next {formatDate(schedule.next_due)}</span>
                    {schedule.last_started_at && <div className="muted small">Last started {formatDate(schedule.last_started_at.slice(0, 10))}</div>}
                  </div>
                  {canPost && schedule.active && <button className="btn btn-ghost btn-sm" type="button" disabled={saving} onClick={() => void startCycle(schedule)}>Start count</button>}
                </li>
              ))}</ul>
            )}
          </section>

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
                  {c.status === "draft" && <><button className="btn btn-ghost btn-sm" onClick={() => void openCountEditor(c)}>Enter counts</button><button className="btn btn-ghost btn-sm" onClick={() => void countAction(c, "submit")}>Submit</button></>}
                  {c.status === "submitted" && <><button className="btn btn-primary btn-sm" onClick={() => void countAction(c, "approve")}>Approve</button><button className="btn btn-ghost btn-sm" onClick={() => void decideVariance(c, "approve")}>Approve variance</button><button className="btn btn-ghost btn-sm" onClick={() => void decideVariance(c, "reject")}>Reject variance</button></>}
                  {c.status === "approved" && <button className="btn btn-primary btn-sm" onClick={() => void countAction(c, "post")}>Post</button>}
                </td></tr>)}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {binWarehouse && <BinStock me={me} warehouse={binWarehouse} materials={materials} onClose={() => setBinWarehouse(null)} />}

      {countEditor && (
        <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setCountEditor(null); }}>
          <form className="modal-card" onSubmit={saveCountLines}>
            <div className="card-head"><div><h3>Record counts · {countEditor.count_number}</h3><p className="muted">Enter the physical quantity for each material.</p></div><button type="button" className="icon-btn" onClick={() => setCountEditor(null)} aria-label="Close">×</button></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Material</th><th className="num">Expected</th><th className="num">Counted</th><th>Notes</th></tr></thead>
              <tbody>{countEditor.lines.map((line, index) => (
                <tr key={line.id}>
                  <td><strong>{line.material_name}</strong><div className="muted small mono">{line.material_code}</div></td>
                  <td className="num">{line.expected_quantity}</td>
                  <td className="num"><input inputMode="decimal" value={line.counted_quantity}
                    onChange={(event) => setCountEditor({ ...countEditor, lines: countEditor.lines.map((row, i) => i === index ? { ...row, counted_quantity: event.target.value } : row) })} required /></td>
                  <td><input value={line.notes} onChange={(event) => setCountEditor({ ...countEditor, lines: countEditor.lines.map((row, i) => i === index ? { ...row, notes: event.target.value } : row) })} /></td>
                </tr>
              ))}</tbody>
            </table></div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save counts</button><button className="btn btn-ghost" type="button" onClick={() => setCountEditor(null)}>Cancel</button></div>
          </form>
        </div>
      )}

      {showScan && (
        <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setShowScan(false); }}>
          <form className="modal-card" onSubmit={submitScan}>
            <div className="card-head"><div><h3>Scan and issue stock</h3><p className="muted">Scan a material barcode or type its code.</p></div><button type="button" className="icon-btn" onClick={() => setShowScan(false)} aria-label="Close">×</button></div>
            <div className="form-grid">
              <label>Barcode / code<input value={scanForm.barcode} onChange={(event) => setScanForm({ ...scanForm, barcode: event.target.value })} autoFocus required /></label>
              <label>Quantity<input inputMode="decimal" value={scanForm.quantity} onChange={(event) => setScanForm({ ...scanForm, quantity: event.target.value })} required /></label>
              <label>Warehouse<select value={scanForm.location_id} onChange={(event) => setScanForm({ ...scanForm, location_id: event.target.value })} required><option value="">Select warehouse</option>{warehouses.map((warehouse) => <option key={warehouse.id} value={warehouse.id}>{warehouse.name}</option>)}</select></label>
              <label>Notes<input value={scanForm.notes} onChange={(event) => setScanForm({ ...scanForm, notes: event.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>{saving ? "Issuing…" : "Issue stock"}</button><button type="button" className="btn btn-ghost" onClick={() => setShowScan(false)}>Cancel</button></div>
          </form>
        </div>
      )}
    </div>
  );
}

-- Industry-specific production route templates.

CREATE TABLE vertical_templates (
  key         VARCHAR(60) PRIMARY KEY,
  name        VARCHAR(160) NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  route_name  VARCHAR(160) NOT NULL,
  stages      JSONB NOT NULL DEFAULT '[]'::jsonb,
  sort_order  INT NOT NULL DEFAULT 0
);

INSERT INTO vertical_templates (key, name, description, route_name, stages, sort_order) VALUES
  ('knitting', 'Knitting unit', 'Yarn to greige fabric with in-process inspection.', 'Knitting',
   '[{"name":"Yarn winding","stage_code":"WIND","qc_required":false},{"name":"Knitting","stage_code":"KNIT","qc_required":false},{"name":"Fabric inspection","stage_code":"INSP","qc_required":true}]'::jsonb, 10),
  ('dyeing', 'Dyeing and finishing', 'Pre-treatment through dyeing, washing and finishing.', 'Dyeing & finishing',
   '[{"name":"Pre-treatment","stage_code":"PRE","qc_required":false},{"name":"Dyeing","stage_code":"DYE","qc_required":false},{"name":"Washing","stage_code":"WASH","qc_required":false},{"name":"Finishing","stage_code":"FIN","qc_required":false},{"name":"Quality check","stage_code":"QC","qc_required":true}]'::jsonb, 20),
  ('stitching', 'Stitching line', 'Cut-make-trim flow for garment stitching.', 'Stitching',
   '[{"name":"Cutting","stage_code":"CUT","qc_required":false},{"name":"Stitching","stage_code":"STITCH","qc_required":false},{"name":"Overlock","stage_code":"OVER","qc_required":false},{"name":"Finishing","stage_code":"FIN","qc_required":false},{"name":"Quality check","stage_code":"QC","qc_required":true},{"name":"Packing","stage_code":"PACK","qc_required":false}]'::jsonb, 30),
  ('garment_assembly', 'Garment assembly', 'Assembly, pressing, inspection and packing.', 'Garment assembly',
   '[{"name":"Cutting","stage_code":"CUT","qc_required":false},{"name":"Sewing","stage_code":"SEW","qc_required":false},{"name":"Attaching","stage_code":"ATTACH","qc_required":false},{"name":"Pressing","stage_code":"PRESS","qc_required":false},{"name":"Quality check","stage_code":"QC","qc_required":true},{"name":"Packing","stage_code":"PACK","qc_required":false}]'::jsonb, 40),
  ('fabric_processing', 'Fabric processing', 'Grey inspection, processing and dispatch QC.', 'Fabric processing',
   '[{"name":"Grey inspection","stage_code":"GREY","qc_required":true},{"name":"Processing","stage_code":"PROC","qc_required":false},{"name":"Calendering","stage_code":"CAL","qc_required":false},{"name":"Folding","stage_code":"FOLD","qc_required":false},{"name":"Dispatch QC","stage_code":"DQC","qc_required":true}]'::jsonb, 50)
ON CONFLICT (key) DO NOTHING;

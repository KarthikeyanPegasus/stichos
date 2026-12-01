package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func (e *testEnv) uploadFile(t *testing.T, path, token string, fields map[string]string, filename string, content []byte) (*http.Response, []byte) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for key, value := range fields {
		_ = writer.WriteField(key, value)
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("multipart: %v", err)
	}
	_, _ = part.Write(content)
	_ = writer.Close()
	req, err := http.NewRequest(http.MethodPost, e.server.URL+path, body)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestAttachmentsImportExport(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "files@sewio.test", "SuperSecret123", "Files Owner", "Files Works")
	token := registered.Data.SessionToken

	// Attachment upload, list, download and delete.
	resp, body := env.uploadFile(t, "/api/v1/attachments", token,
		map[string]string{"entity_type": "customer"}, "note.txt", []byte("hello attachment"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload attachment: %d %s", resp.StatusCode, body)
	}
	var attachmentOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &attachmentOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/attachments?entity_type=customer", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "note.txt") {
		t.Fatalf("list attachments: %d %s", resp.StatusCode, body)
	}
	req, _ := http.NewRequest(http.MethodGet, env.server.URL+"/api/v1/attachments/"+attachmentOut.Data.ID+"/download", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	download, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	content, _ := io.ReadAll(download.Body)
	download.Body.Close()
	if string(content) != "hello attachment" {
		t.Fatalf("download content = %q", content)
	}

	// CSV import: two valid rows and one invalid row.
	csvData := "name,phone,email,gstin,payment_terms_days\nImport One,+919000000001,one@import.test,,30\nImport Two,+919000000002,,,15\nBad Row,,not-an-email,,\n"
	resp, body = env.uploadFile(t, "/api/v1/imports/customers", token, nil, "customers.csv", []byte(csvData))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("import upload: %d %s", resp.StatusCode, body)
	}
	var importOut struct {
		Data struct {
			Job importJob `json:"job"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &importOut)
	job := importOut.Data.Job
	if job.ValidRows != 2 || job.ErrorRows != 1 {
		t.Fatalf("import counts: %+v", job)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"imported_rows":2`) {
		t.Fatalf("confirm import: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers?q=Import", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Import One") || !strings.Contains(string(body), "Import Two") {
		t.Fatalf("imported customers: %d %s", resp.StatusCode, body)
	}

	// XLSX import uses the same validation and confirmation pipeline.
	book := excelize.NewFile()
	sheet := book.GetSheetName(0)
	_ = book.SetSheetRow(sheet, "A1", &[]any{"name", "phone", "email", "gstin", "payment_terms_days"})
	_ = book.SetSheetRow(sheet, "A2", &[]any{"XLSX One", "+919000000003", "xlsx1@import.test", "", "20"})
	_ = book.SetSheetRow(sheet, "A3", &[]any{"XLSX Two", "+919000000004", "", "", "10"})
	xlsxBuf, err := book.WriteToBuffer()
	if err != nil {
		t.Fatalf("write xlsx: %v", err)
	}
	book.Close()
	resp, body = env.uploadFile(t, "/api/v1/imports/customers", token, nil, "customers.xlsx", xlsxBuf.Bytes())
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("xlsx import upload: %d %s", resp.StatusCode, body)
	}
	var xlsxImport struct {
		Data struct {
			Job importJob `json:"job"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &xlsxImport)
	if xlsxImport.Data.Job.ValidRows != 2 || xlsxImport.Data.Job.ErrorRows != 0 {
		t.Fatalf("xlsx import counts: %+v", xlsxImport.Data.Job)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+xlsxImport.Data.Job.ID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm xlsx import: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers?q=XLSX", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "XLSX One") {
		t.Fatalf("xlsx customers: %d %s", resp.StatusCode, body)
	}

	// Export customers to CSV.
	resp, body = env.do(t, http.MethodPost, "/api/v1/exports", token, map[string]any{"dataset": "customers"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("export: %d %s", resp.StatusCode, body)
	}
	var exportOut struct {
		Data struct {
			ID          string `json:"id"`
			DownloadURL string `json:"download_url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &exportOut)
	req, _ = http.NewRequest(http.MethodGet, env.server.URL+exportOut.Data.DownloadURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	exportResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("download export: %v", err)
	}
	csvBytes, _ := io.ReadAll(exportResp.Body)
	exportResp.Body.Close()
	if !strings.Contains(string(csvBytes), "Import One") || !strings.Contains(string(csvBytes), "code,name") {
		t.Fatalf("export csv: %s", csvBytes)
	}

	// XLSX export job.
	resp, body = env.do(t, http.MethodPost, "/api/v1/exports", token, map[string]any{"dataset": "customers", "format": "xlsx"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("xlsx export: %d %s", resp.StatusCode, body)
	}
	var xlsxExport struct {
		Data struct {
			DownloadURL string `json:"download_url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &xlsxExport)
	req, _ = http.NewRequest(http.MethodGet, env.server.URL+xlsxExport.Data.DownloadURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	xlsxResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("download xlsx export: %v", err)
	}
	xlsxBytes, _ := io.ReadAll(xlsxResp.Body)
	xlsxResp.Body.Close()
	if len(xlsxBytes) < 4 || string(xlsxBytes[:2]) != "PK" {
		t.Fatalf("xlsx export is not a ZIP/XLSX file: %q", xlsxBytes[:min(8, len(xlsxBytes))])
	}
	if !strings.Contains(xlsxResp.Header.Get("Content-Type"), "spreadsheetml") {
		t.Fatalf("xlsx content type: %s", xlsxResp.Header.Get("Content-Type"))
	}

	// Cross-tenant attachment access is not possible.
	other := env.register(t, "other-files@sewio.test", "SuperSecret123", "Other", "Other Works")
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/attachments/"+attachmentOut.Data.ID, other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant delete status = %d, want 404", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/attachments/"+attachmentOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete attachment: %d %s", resp.StatusCode, body)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

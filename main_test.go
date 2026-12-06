package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	store := &AppStore{
		users:  make(map[string]User),
		cargos: make(map[string]Cargo),
	}
	store.seedDefaultUsers(context.Background())
	store.seedDefaultCargos()
	return newRouter(store)
}

func doJSONReq(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func loginHelper(t *testing.T, h http.Handler, email, password, mode string) string {
	t.Helper()
	rr := doJSONReq(t, h, http.MethodPost, "/api/auth/login", "", LoginRequest{
		Email:     email,
		Password:  password,
		LoginMode: mode,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("login %s failed with %d: %s", email, rr.Code, rr.Body.String())
	}
	var resp AuthResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	return resp.Token
}

func TestCargoApprovalAndWaybillWorkflow(t *testing.T) {
	h := newTestRouter(t)

	tokenPengirim := loginHelper(t, h, "pengirim@astramitra.co.id", "pengirim123", "")
	tokenTrukMandiri := loginHelper(t, h, "truk.mandiri@jalurmuat.id", "truk123", "mandiri")
	tokenAdmin := loginHelper(t, h, "admin@jalurmuat.id", "admin123", "")

	// 1. Pengirim membuat listing kargo -> status harus pending_review
	rrPost := doJSONReq(t, h, http.MethodPost, "/api/cargos", tokenPengirim, map[string]any{
		"origin_city":      "Bekasi",
		"destination_city": "Solo",
		"cargo_items":      "Mesin Cetak Industri",
		"weight_tons":      6.5,
		"truck_type":       "Truk Bak",
		"recipient_name":   "PT Solo Print Sejahtera",
		"deadline_arrival": "30 Nov 2026, 15:00 WIB",
		"rate_idr":         7000000,
	})
	if rrPost.Code != http.StatusCreated {
		t.Fatalf("create cargo expected 201, got %d: %s", rrPost.Code, rrPost.Body.String())
	}
	var created Cargo
	_ = json.Unmarshal(rrPost.Body.Bytes(), &created)
	if created.Status != StatusPendingReview {
		t.Fatalf("expected status %s, got %s", StatusPendingReview, created.Status)
	}

	// 2. Operator truk tidak boleh melihat kargo pending_review di bursa
	rrListTruk := doJSONReq(t, h, http.MethodGet, "/api/cargos", tokenTrukMandiri, nil)
	if rrListTruk.Code != http.StatusOK {
		t.Fatalf("list cargos failed: %d", rrListTruk.Code)
	}
	var trukCargos []Cargo
	_ = json.Unmarshal(rrListTruk.Body.Bytes(), &trukCargos)
	for _, c := range trukCargos {
		if c.ID == created.ID {
			t.Fatalf("pending_review cargo %s should not be visible to operator_truk", created.ID)
		}
	}

	// 3. Admin broker menyetujui kargo -> status menjadi available
	rrApprove := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/approve", tokenAdmin, map[string]string{
		"note": "Data lengkap dan valid",
	})
	if rrApprove.Code != http.StatusOK {
		t.Fatalf("approve expected 200, got %d: %s", rrApprove.Code, rrApprove.Body.String())
	}
	var approved Cargo
	_ = json.Unmarshal(rrApprove.Body.Bytes(), &approved)
	if approved.Status != StatusAvailable {
		t.Fatalf("expected status %s after approve, got %s", StatusAvailable, approved.Status)
	}

	rrClaim := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/claim", tokenTrukMandiri, map[string]any{
		"carrier_type": "Perusahaan",                  // mencoba menyamar sebagai Perusahaan
		"carrier_name": "PT Lintas Nusantara Ekspres", // mencoba mencatut nama PT lain
		"driver_name":  "Dedi Kurniawan",
		"truck_type":   "Truk Bak",
		"truck_brand":  "Mitsubishi Canter FE 74",
		"truck_plate":  "b 1234 xyz",
		"rate_idr":     99000000, // mencoba mengubah harga sepihak harus diabaikan
	})
	if rrClaim.Code != http.StatusOK {
		t.Fatalf("claim expected 200, got %d: %s", rrClaim.Code, rrClaim.Body.String())
	}
	var claimed Cargo
	_ = json.Unmarshal(rrClaim.Body.Bytes(), &claimed)
	if claimed.Status != StatusClaimed || claimed.CarrierType != "Mandiri" || claimed.CarrierName != "Mandiri" || claimed.TruckPlate != "B 1234 XYZ" || claimed.RateIDR != 7000000 {
		t.Fatalf("unexpected claimed cargo state: %+v", claimed)
	}

	// 4b. Tidak boleh melompat langsung ke confirm-delivery sebelum confirm-loading
	rrPrematureDeliver := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/confirm-delivery", tokenTrukMandiri, ConfirmDeliveryRequest{
		RecipientSignName: "Budi Penerima",
	})
	if rrPrematureDeliver.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when confirming delivery before loading, got %d", rrPrematureDeliver.Code)
	}

	// 5. Operator truk mengkonfirmasi sudah dimuat dengan TTD digital pengirim & truk -> status loading_confirmed & waybill_number terbit
	rrLoad := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/confirm-loading", tokenTrukMandiri, ConfirmLoadingRequest{
		ShipperSignName:  "Rina Kusuma",
		ShipperSignature: "data:image/png;base64,shipperSig==",
		CarrierSignName:  "Dedi Kurniawan",
		CarrierSignature: "data:image/png;base64,carrierSig==",
	})
	if rrLoad.Code != http.StatusOK {
		t.Fatalf("confirm-loading expected 200, got %d: %s", rrLoad.Code, rrLoad.Body.String())
	}
	var loaded Cargo
	_ = json.Unmarshal(rrLoad.Body.Bytes(), &loaded)
	if loaded.Status != StatusLoadingConfirmed || loaded.WaybillNumber == "" || loaded.ShipperSignature == "" || loaded.CarrierSignature == "" {
		t.Fatalf("expected loading_confirmed with waybill number and both digital signatures, got %+v", loaded)
	}

	// 5b. Operator truk menandai sudah tiba di lokasi penerima -> status arrived
	// 5a. Tidak boleh langsung confirm-delivery saat masih loading_confirmed (belum arrive)
	// 5a. Tidak boleh langsung confirm-delivery saat masih loading_confirmed (belum arrive)
	rrDeliverBeforeArrive := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/confirm-delivery", tokenTrukMandiri, ConfirmDeliveryRequest{
		RecipientSignName:  "Budi Penerima",
		RecipientSignature: "data:image/png;base64,iVBORw0KGgo=",
	})
	if rrDeliverBeforeArrive.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when confirming delivery before status arrived, got %d", rrDeliverBeforeArrive.Code)
	}

	// 5b. Operator truk menandai sudah tiba di lokasi penerima -> status arrived
	rrArrive := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/arrive", tokenTrukMandiri, nil)
	if rrArrive.Code != http.StatusOK {
		t.Fatalf("arrive expected 200, got %d: %s", rrArrive.Code, rrArrive.Body.String())
	}
	var arrived Cargo
	_ = json.Unmarshal(rrArrive.Body.Bytes(), &arrived)
	if arrived.Status != StatusArrived || arrived.ArrivedAt == "" {
		t.Fatalf("expected status arrived with arrived_at, got %+v", arrived)
	}

	// 5c. Pengirim barang di kota asal & Admin Broker dilarang melakukan TTD Perusahaan Penerima
	rrShipperDeliver := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/confirm-delivery", tokenPengirim, ConfirmDeliveryRequest{
		RecipientSignName:  "Rina Kusuma (Pengirim)",
		RecipientSignature: "data:image/png;base64,iVBORw0KGgo=",
	})
	if rrShipperDeliver.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when original shipper attempts recipient sign, got %d", rrShipperDeliver.Code)
	}

	rrAdminDeliver := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/confirm-delivery", tokenAdmin, ConfirmDeliveryRequest{
		RecipientSignName:  "Andi Pratama (Admin)",
		RecipientSignature: "data:image/png;base64,iVBORw0KGgo=",
	})
	if rrAdminDeliver.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when admin broker attempts recipient sign, got %d", rrAdminDeliver.Code)
	}

	// 5d. Konfirmasi penerima tanpa gambar TTD digital harus ditolak (400)
	rrDeliverNoSig := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/confirm-delivery", tokenTrukMandiri, ConfirmDeliveryRequest{
		RecipientSignName: "Budi Penerima (PT Solo Print Sejahtera)",
	})
	if rrDeliverNoSig.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when recipient signature image is empty, got %d", rrDeliverNoSig.Code)
	}

	// 6. Barang sampai -> TTD Perusahaan Penerima -> status delivered
	rrDeliver := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/confirm-delivery", tokenTrukMandiri, ConfirmDeliveryRequest{
		RecipientSignName:  "Budi Penerima (PT Solo Print Sejahtera)",
		RecipientSignature: "data:image/png;base64,iVBORw0KGgo=",
	})
	if rrDeliver.Code != http.StatusOK {
		t.Fatalf("confirm-delivery expected 200, got %d: %s", rrDeliver.Code, rrDeliver.Body.String())
	}
	var delivered Cargo
	_ = json.Unmarshal(rrDeliver.Body.Bytes(), &delivered)
	if delivered.Status != StatusDelivered || delivered.RecipientSignName == "" || delivered.RecipientSignature == "" {
		t.Fatalf("expected delivered with recipient signature, got %+v", delivered)
	}

	// 7. Admin broker tidak boleh me-review ulang kargo yang sudah selesai/berjalan (harus 400)
	rrReApprove := doJSONReq(t, h, http.MethodPost, "/api/cargos/"+created.ID+"/approve", tokenAdmin, map[string]string{
		"note": "Coba ubah status kembali ke available",
	})
	if rrReApprove.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when admin re-approves delivered cargo, got %d", rrReApprove.Code)
	}
}

func TestDataIsolationAndAdminRestriction(t *testing.T) {
	h := newTestRouter(t)

	tokenAdmin := loginHelper(t, h, "admin@jalurmuat.id", "admin123", "")
	tokenTrukMandiri := loginHelper(t, h, "truk.mandiri@jalurmuat.id", "truk123", "mandiri")
	tokenTrukPT := loginHelper(t, h, "truk.pt@lintasnusantara.co.id", "truk123", "perusahaan")

	// 1. Admin broker tidak bisa mengklaim atau confirm-loading muatan
	rrAdminClaim := doJSONReq(t, h, http.MethodPost, "/api/cargos/JM-CRG-101/claim", tokenAdmin, ClaimRequest{
		DriverName: "Admin",
		TruckPlate: "B 1111 XX",
	})
	if rrAdminClaim.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for admin claim, got %d", rrAdminClaim.Code)
	}

	// 2. Truk Mandiri mengklaim JM-CRG-101
	rrClaim := doJSONReq(t, h, http.MethodPost, "/api/cargos/JM-CRG-101/claim", tokenTrukMandiri, ClaimRequest{
		CarrierType: "Mandiri",
		DriverName:  "Dedi Kurniawan",
		TruckType:   "Truk Medium",
		TruckBrand:  "Canter",
		TruckPlate:  "B 7777 AA",
	})
	if rrClaim.Code != http.StatusOK {
		t.Fatalf("claim failed: %d: %s", rrClaim.Code, rrClaim.Body.String())
	}

	// 3. Truk PT tidak boleh melihat JM-CRG-101 yang sudah diklaim oleh Truk Mandiri
	rrListPT := doJSONReq(t, h, http.MethodGet, "/api/cargos", tokenTrukPT, nil)
	var ptCargos []Cargo
	_ = json.Unmarshal(rrListPT.Body.Bytes(), &ptCargos)
	for _, c := range ptCargos {
		if c.ID == "JM-CRG-101" {
			t.Fatalf("claimed cargo JM-CRG-101 of Mandiri driver must not be visible to Truk PT")
		}
	}

	// 4. Truk PT tidak boleh confirm-loading muatan milik Truk Mandiri
	// 4. Truk PT tidak boleh confirm-loading atau memanggil /complete pada muatan milik Truk Mandiri
	rrPTLoad := doJSONReq(t, h, http.MethodPost, "/api/cargos/JM-CRG-101/confirm-loading", tokenTrukPT, ConfirmLoadingRequest{})
	if rrPTLoad.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when Truk PT confirms loading of Mandiri cargo, got %d", rrPTLoad.Code)
	}

	rrPTDeliver := doJSONReq(t, h, http.MethodPost, "/api/cargos/JM-CRG-101/confirm-delivery", tokenTrukPT, ConfirmDeliveryRequest{
		RecipientSignName:  "Penerima Palsu",
		RecipientSignature: "data:image/png;base64,iVBORw0KGgo=",
	})
	if rrPTDeliver.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when Truk PT calls confirm-delivery on Mandiri cargo, got %d", rrPTDeliver.Code)
	}

	// 4b. Klaim ganda pada muatan yang sama harus ditolak
	rrDoubleClaim := doJSONReq(t, h, http.MethodPost, "/api/cargos/JM-CRG-101/claim", tokenTrukPT, ClaimRequest{
		DriverName: "Bambang",
		TruckPlate: "B 8888 BB",
	})
	if rrDoubleClaim.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on duplicate claim, got %d", rrDoubleClaim.Code)
	}

	// 5. Pengirim lain hanya melihat muatannya sendiri & tidak bisa memalsukan shipper_name
	rrRegOther := doJSONReq(t, h, http.MethodPost, "/api/auth/register", "", RegisterRequest{
		Name:         "Siti Lain",
		Email:        "siti@perusahaanlain.co.id",
		Password:     "password123",
		Role:         RoleOperatorPengirim,
		EntityType:   EntityBadanUsaha,
		BusinessForm: "PT",
		CompanyName:  "PT Perusahaan Lain",
	})
	if rrRegOther.Code != http.StatusCreated {
		t.Fatalf("register other shipper failed: %d: %s", rrRegOther.Code, rrRegOther.Body.String())
	}
	var otherAuth AuthResponse
	_ = json.Unmarshal(rrRegOther.Body.Bytes(), &otherAuth)

	rrListOther := doJSONReq(t, h, http.MethodGet, "/api/cargos", otherAuth.Token, nil)
	var otherCargos []Cargo
	_ = json.Unmarshal(rrListOther.Body.Bytes(), &otherCargos)
	if len(otherCargos) != 0 {
		t.Fatalf("other shipper should see 0 cargos of Astra Mitra / Polimer, got %d", len(otherCargos))
	}

	rrSpoofShipper := doJSONReq(t, h, http.MethodPost, "/api/cargos", otherAuth.Token, map[string]any{
		"shipper_name":     "PT Astra Mitra Komponen", // mencoba menyamar
		"recipient_name":   "PT Tujuan",
		"origin_city":      "Serang",
		"destination_city": "Jakarta",
		"cargo_items":      "Barang Uji",
		"weight_tons":      2.0,
		"rate_idr":         1500000,
	})
	if rrSpoofShipper.Code != http.StatusCreated {
		t.Fatalf("create cargo expected 201, got %d: %s", rrSpoofShipper.Code, rrSpoofShipper.Body.String())
	}
	var spoofedCreated Cargo
	_ = json.Unmarshal(rrSpoofShipper.Body.Bytes(), &spoofedCreated)
	if spoofedCreated.ShipperName != "PT Perusahaan Lain" {
		t.Fatalf("expected shipper_name forced to 'PT Perusahaan Lain', got %q", spoofedCreated.ShipperName)
	}

	// 6. Registrasi badan usaha dengan nama perusahaan yang sudah terdaftar harus ditolak (409)
	rrDupCompany := doJSONReq(t, h, http.MethodPost, "/api/auth/register", "", RegisterRequest{
		Name:         "Peniru Astra",
		Email:        "peniru@fake.co.id",
		Password:     "password123",
		Role:         RoleOperatorPengirim,
		EntityType:   EntityBadanUsaha,
		BusinessForm: "PT",
		CompanyName:  "PT Astra Mitra Komponen",
	})
	if rrDupCompany.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate company_name, got %d", rrDupCompany.Code)
	}

	// 7. Akun non-truk dilarang memakai login_mode mandiri/perusahaan
	// 6b. Akun perseorangan dilarang mendaftar dengan awalan badan usaha (PT/CV/UD)
	rrFakePersonalPT := doJSONReq(t, h, http.MethodPost, "/api/auth/register", "", RegisterRequest{
		Name:       "PT Palsu Perseorangan",
		Email:      "palsu@personal.id",
		Password:   "password123",
		Role:       RoleOperatorPengirim,
		EntityType: EntityPerseorangan,
	})
	if rrFakePersonalPT.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when perseorangan uses PT prefix, got %d", rrFakePersonalPT.Code)
	}

	// 6c. Pengirim tidak boleh mengisi nama penerima sama dengan pengirim sendiri
	rrSelfRecipient := doJSONReq(t, h, http.MethodPost, "/api/cargos", otherAuth.Token, map[string]any{
		"recipient_name":   "PT Perusahaan Lain",
		"origin_city":      "Serang",
		"destination_city": "Jakarta",
		"cargo_items":      "Barang Uji",
		"weight_tons":      2.0,
		"rate_idr":         1500000,
	})
	if rrSelfRecipient.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when recipient_name equals shipper_name, got %d", rrSelfRecipient.Code)
	}

	// 7. Akun non-truk dilarang memakai login_mode mandiri/perusahaan
	rrWrongLoginMode := doJSONReq(t, h, http.MethodPost, "/api/auth/login", "", LoginRequest{
		Email:     "pengirim@astramitra.co.id",
		Password:  "pengirim123",
		LoginMode: "mandiri",
	})
	if rrWrongLoginMode.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-truck user uses login_mode, got %d", rrWrongLoginMode.Code)
	}

	rrListAdmin := doJSONReq(t, h, http.MethodGet, "/api/cargos", tokenAdmin, nil)
	var adminCargos []Cargo
	_ = json.Unmarshal(rrListAdmin.Body.Bytes(), &adminCargos)
	if len(adminCargos) < 4 {
		t.Fatalf("admin should see all cargos (>=4), got %d", len(adminCargos))
	}
}

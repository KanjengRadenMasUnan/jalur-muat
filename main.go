package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	firebase "firebase.google.com/go/v4"
	"github.com/golang-jwt/jwt/v4"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
)

// Role konstanta
const (
	RoleAdminBroker      = "admin_broker"
	RoleOperatorPengirim = "operator_pengirim"
	RoleOperatorTruk     = "operator_truk"
)

// EntityType konstanta
const (
	EntityPerseorangan = "perseorangan"
	EntityBadanUsaha   = "badan_usaha"
)

// Cargo Status konstanta
const (
	StatusPendingReview    = "pending_review"
	StatusRejected         = "rejected"
	StatusAvailable        = "available"
	StatusClaimed          = "claimed"
	StatusLoadingConfirmed = "loading_confirmed"
	StatusArrived          = "arrived"
	StatusDelivered        = "delivered"
)

type User struct {
	ID           string `json:"id" firestore:"-"`
	Name         string `json:"name" firestore:"name"`
	Email        string `json:"email" firestore:"email"`
	Phone        string `json:"phone" firestore:"phone"`
	PasswordHash string `json:"-" firestore:"password_hash"`
	Role         string `json:"role" firestore:"role"`                   // admin_broker | operator_pengirim | operator_truk
	EntityType   string `json:"entity_type" firestore:"entity_type"`     // perseorangan | badan_usaha
	BusinessForm string `json:"business_form" firestore:"business_form"` // Mandiri | CV | PT
	CompanyName  string `json:"company_name" firestore:"company_name"`
	CreatedAt    string `json:"created_at" firestore:"created_at"`
}

type Cargo struct {
	ID                 string  `json:"id" firestore:"-"`
	CargoCode          string  `json:"cargo_code" firestore:"cargo_code"`
	ShipperName        string  `json:"shipper_name" firestore:"shipper_name"`
	ShipperType        string  `json:"shipper_type" firestore:"shipper_type"`
	RecipientName      string  `json:"recipient_name" firestore:"recipient_name"`
	OriginCity         string  `json:"origin_city" firestore:"origin_city"`
	OriginAddress      string  `json:"origin_address" firestore:"origin_address"`
	DestinationCity    string  `json:"destination_city" firestore:"destination_city"`
	DestinationAddress string  `json:"destination_address" firestore:"destination_address"`
	CargoItems         string  `json:"cargo_items" firestore:"cargo_items"`
	CargoNotes         string  `json:"cargo_notes" firestore:"cargo_notes"`
	WeightTons         float64 `json:"weight_tons" firestore:"weight_tons"`
	VolumeCbm          float64 `json:"volume_cbm" firestore:"volume_cbm"`
	Dimensions         string  `json:"dimensions" firestore:"dimensions"`
	TruckType          string  `json:"truck_type" firestore:"truck_type"`
	LoadingSchedule    string  `json:"loading_schedule" firestore:"loading_schedule"`
	EstimatedArrival   string  `json:"estimated_arrival" firestore:"estimated_arrival"`
	DeadlineArrival    string  `json:"deadline_arrival" firestore:"deadline_arrival"`
	RateIDR            int64   `json:"rate_idr" firestore:"rate_idr"`
	Status             string  `json:"status" firestore:"status"`
	ReviewNote         string  `json:"review_note" firestore:"review_note"`
	ReviewedBy         string  `json:"reviewed_by" firestore:"reviewed_by"`
	ReviewedAt         string  `json:"reviewed_at" firestore:"reviewed_at"`
	CarrierName        string  `json:"carrier_name" firestore:"carrier_name"`
	CarrierType        string  `json:"carrier_type" firestore:"carrier_type"`
	ClaimedByUserID    string  `json:"claimed_by_user_id" firestore:"claimed_by_user_id"`
	DriverName         string  `json:"driver_name" firestore:"driver_name"`
	DriverPhone        string  `json:"driver_phone" firestore:"driver_phone"`
	TruckBrand         string  `json:"truck_brand" firestore:"truck_brand"`
	TruckPlate         string  `json:"truck_plate" firestore:"truck_plate"`
	AssignedTruckType  string  `json:"assigned_truck_type" firestore:"assigned_truck_type"`
	WaybillNumber      string  `json:"waybill_number" firestore:"waybill_number"`
	LoadedAt           string  `json:"loaded_at" firestore:"loaded_at"`
	ShipperSignName    string  `json:"shipper_sign_name" firestore:"shipper_sign_name"`
	ShipperSignature   string  `json:"shipper_signature" firestore:"shipper_signature"`
	CarrierSignName    string  `json:"carrier_sign_name" firestore:"carrier_sign_name"`
	CarrierSignature   string  `json:"carrier_signature" firestore:"carrier_signature"`
	RecipientSignName  string  `json:"recipient_sign_name" firestore:"recipient_sign_name"`
	CurrentLocation    string  `json:"current_location" firestore:"current_location"`
	RecipientSignature string  `json:"recipient_signature" firestore:"recipient_signature"`
	ArrivedAt          string  `json:"arrived_at" firestore:"arrived_at"`
	DeliveredAt        string  `json:"delivered_at" firestore:"delivered_at"`
	CreatedByUserID    string  `json:"created_by_user_id" firestore:"created_by_user_id"`
}

type RegisterRequest struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Password     string `json:"password"`
	Role         string `json:"role"`          // operator_pengirim | operator_truk
	EntityType   string `json:"entity_type"`   // perseorangan | badan_usaha
	BusinessForm string `json:"business_form"` // Mandiri | CV | PT
	CompanyName  string `json:"company_name"`
}

type LoginRequest struct {
	Email     string `json:"email"`
	Password  string `json:"password"`
	LoginMode string `json:"login_mode"` // optional: "" | "mandiri" | "perusahaan"
}

type AuthResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

type ReviewRequest struct {
	Note string `json:"note"`
}

type ClaimRequest struct {
	CarrierName string `json:"carrier_name"`
	CarrierType string `json:"carrier_type"`
	DriverName  string `json:"driver_name"`
	DriverPhone string `json:"driver_phone"`
	TruckType   string `json:"truck_type"`
	TruckBrand  string `json:"truck_brand"`
	TruckPlate  string `json:"truck_plate"`
}

type PaginatedResponse struct {
	Data       interface{} `json:"data"`
	Page       int         `json:"page"`
	Limit      int         `json:"limit"`
	Total      int         `json:"total"`
	TotalPages int         `json:"total_pages"`
}

type ConfirmLoadingRequest struct {
	ShipperSignName  string `json:"shipper_sign_name"`
	ShipperSignature string `json:"shipper_signature"`
	CarrierSignName  string `json:"carrier_sign_name"`
	CarrierSignature string `json:"carrier_signature"`
	LoadingNotes     string `json:"loading_notes"`
}

type ConfirmDeliveryRequest struct {
	RecipientSignName  string `json:"recipient_sign_name"`
	RecipientSignature string `json:"recipient_signature"`
}

type contextKey string

const userContextKey contextKey = "authUser"

var jwtSecret []byte

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvRequired(key string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	log.Fatalf("FATAL: Environment variable %s wajib diset. Server tidak dapat dimulai tanpa konfigurasi keamanan.", key)
	return ""
}

// AppStore membungkus Firestore sekaligus fallback in-memory jika Firestore tidak dapat diakses.
type AppStore struct {
	fsClient *firestore.Client
	mu       sync.RWMutex
	users    map[string]User  // keyed by lowercase email
	cargos   map[string]Cargo // keyed by ID
}

func NewAppStore(ctx context.Context) *AppStore {
	store := &AppStore{
		users:  make(map[string]User),
		cargos: make(map[string]Cargo),
	}

	if _, err := os.Stat("serviceAccountKey.json"); err == nil {
		opt := option.WithCredentialsFile("serviceAccountKey.json")
		app, err := firebase.NewApp(ctx, nil, opt)
		if err != nil {
			log.Printf("Peringatan: gagal inisiasi Firebase (%v), menggunakan penyimpanan in-memory.", err)
		} else if client, err := app.Firestore(ctx); err != nil {
			log.Printf("Peringatan: gagal menghubungkan Firestore (%v), menggunakan penyimpanan in-memory.", err)
		} else {
			store.fsClient = client
			log.Println("Firestore berhasil terhubung.")
		}
	} else {
		log.Println("serviceAccountKey.json tidak ditemukan, menggunakan penyimpanan in-memory.")
	}

	store.seedDefaultUsers(ctx)
	if store.fsClient == nil {
		store.seedDefaultCargos()
	}
	return store
}

func (s *AppStore) seedDefaultUsers(ctx context.Context) {
	defaults := []struct {
		id           string
		name         string
		email        string
		phone        string
		password     string
		role         string
		entityType   string
		businessForm string
		companyName  string
	}{
		{
			id:           "usr-admin-1",
			name:         "Andi Pratama (Admin Broker)",
			email:        "admin@jalurmuat.id",
			phone:        "0811-1000-2026",
			password:     "admin123",
			role:         RoleAdminBroker,
			entityType:   EntityBadanUsaha,
			businessForm: "PT",
			companyName:  "PT Jalur Muat Nusantara",
		},
		{
			id:           "usr-pengirim-1",
			name:         "Rina Kusuma (Logistik)",
			email:        "pengirim@astramitra.co.id",
			phone:        "0812-2200-3300",
			password:     "pengirim123",
			role:         RoleOperatorPengirim,
			entityType:   EntityBadanUsaha,
			businessForm: "PT",
			companyName:  "PT Astra Mitra Komponen",
		},
		{
			id:           "usr-truk-pt-1",
			name:         "Bambang Hermanto",
			email:        "truk.pt@lintasnusantara.co.id",
			phone:        "0813-4455-6677",
			password:     "truk123",
			role:         RoleOperatorTruk,
			entityType:   EntityBadanUsaha,
			businessForm: "PT",
			companyName:  "PT Lintas Nusantara Ekspres",
		},
		{
			id:           "usr-truk-mandiri-1",
			name:         "Dedi Kurniawan",
			email:        "truk.mandiri@jalurmuat.id",
			phone:        "0857-1129-4401",
			password:     "truk123",
			role:         RoleOperatorTruk,
			entityType:   EntityPerseorangan,
			businessForm: "Mandiri",
			companyName:  "Mandiri",
		},
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, d := range defaults {
		hash, _ := bcrypt.GenerateFromPassword([]byte(d.password), bcrypt.DefaultCost)
		u := User{
			ID:           d.id,
			Name:         d.name,
			Email:        strings.ToLower(d.email),
			Phone:        d.phone,
			PasswordHash: string(hash),
			Role:         d.role,
			EntityType:   d.entityType,
			BusinessForm: d.businessForm,
			CompanyName:  d.companyName,
			CreatedAt:    time.Now().Format(time.RFC3339),
		}
		s.users[u.Email] = u

		if s.fsClient != nil {
			docRef := s.fsClient.Collection("users").Doc(u.ID)
			if _, err := docRef.Get(ctx); err != nil {
				_, _ = docRef.Set(ctx, u)
			}
		}
	}
}

func (s *AppStore) seedDefaultCargos() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cargos) > 0 {
		return
	}
	initial := []Cargo{
		{
			ID:                 "JM-CRG-101",
			CargoCode:          "CRG-2026-0891",
			ShipperName:        "PT Astra Mitra Komponen",
			ShipperType:        "Perusahaan",
			RecipientName:      "PT Surya Motor Perkasa",
			OriginCity:         "Cikarang, Kab. Bekasi",
			OriginAddress:      "Kawasan Industri Jababeka Blok K-12, Cikarang",
			DestinationCity:    "Rungkut, Surabaya",
			DestinationAddress: "Jl. Rungkut Industri Raya No. 48, Surabaya",
			CargoItems:         "Komponen Otomotif & Suku Cadang (Palet)",
			CargoNotes:         "Wajib segel boks, dilarang ditumpuk melebihi 2 tingkat.",
			WeightTons:         8.5,
			VolumeCbm:          32,
			Dimensions:         "720 x 240 x 230 cm (16 Palet Standar)",
			TruckType:          "Truk Medium (Canter / CDD / Fuso)",
			LoadingSchedule:    "28 Nov 2026, 08:00 WIB",
			EstimatedArrival:   "29 Nov 2026, 14:00 WIB",
			DeadlineArrival:    "29 Nov 2026, 14:00 WIB",
			RateIDR:            9500000,
			Status:             StatusAvailable,
			ReviewedBy:         "Andi Pratama (Admin Broker)",
			ReviewedAt:         "27 Nov 2026, 09:00 WIB",
			CreatedByUserID:    "usr-pengirim-1",
		},
		{
			ID:                 "JM-CRG-102",
			CargoCode:          "CRG-2026-0892",
			ShipperName:        "CV Polimer Nusantara",
			ShipperType:        "Perusahaan",
			RecipientName:      "UD Kemasan Jaya Abadi",
			OriginCity:         "Serang, Banten",
			OriginAddress:      "Jl. Raya Cikande KM 68, Serang",
			DestinationCity:    "Bandung, Jawa Barat",
			DestinationAddress: "Kawasan Pergudangan Soekarno Hatta No. 19, Bandung",
			CargoItems:         "Biji Plastik Industri (Karung 25kg)",
			CargoNotes:         "Terpal wajib rangkap dua tahan hujan.",
			WeightTons:         4.2,
			VolumeCbm:          16,
			Dimensions:         "420 x 195 x 190 cm (168 Karung)",
			TruckType:          "Truk Bak",
			LoadingSchedule:    "27 Nov 2026, 16:00 WIB",
			EstimatedArrival:   "28 Nov 2026, 07:00 WIB",
			DeadlineArrival:    "28 Nov 2026, 07:00 WIB",
			RateIDR:            3400000,
			Status:             StatusAvailable,
			ReviewedBy:         "Andi Pratama (Admin Broker)",
			ReviewedAt:         "27 Nov 2026, 09:30 WIB",
			CreatedByUserID:    "usr-pengirim-1",
		},
		{
			ID:                 "JM-CRG-107",
			CargoCode:          "CRG-2026-0897",
			ShipperName:        "PT Astra Mitra Komponen",
			ShipperType:        "Perusahaan",
			RecipientName:      "PT Nusantara Panel Elektrik",
			OriginCity:         "Karawang, Jawa Barat",
			OriginAddress:      "Kawasan Industri KIIC Lot C-5, Karawang",
			DestinationCity:    "Semarang, Jawa Tengah",
			DestinationAddress: "Kawasan Industri Wijaya Kusuma Kav. 11, Semarang",
			CargoItems:         "Panel Listrik & Kabel Gulung Industri",
			CargoNotes:         "Membutuhkan pemeriksaan admin broker sebelum tayang di bursa.",
			WeightTons:         12.0,
			VolumeCbm:          36,
			Dimensions:         "850 x 240 x 210 cm (10 Drum + 8 Crate)",
			TruckType:          "Flatbed",
			LoadingSchedule:    "28 Nov 2026, 13:00 WIB",
			EstimatedArrival:   "29 Nov 2026, 11:00 WIB",
			DeadlineArrival:    "29 Nov 2026, 11:00 WIB",
			RateIDR:            8200000,
			Status:             StatusPendingReview,
			CreatedByUserID:    "usr-pengirim-1",
		},
	}
	for _, c := range initial {
		s.cargos[c.ID] = c
	}
}

func (s *AppStore) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if s.fsClient != nil {
		iter := s.fsClient.Collection("users").Where("email", "==", normalized).Limit(1).Documents(ctx)
		doc, err := iter.Next()
		if err == nil {
			var u User
			if err := doc.DataTo(&u); err == nil {
				u.ID = doc.Ref.ID
				return &u, nil
			}
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if u, ok := s.users[normalized]; ok {
		copyU := u
		return &copyU, nil
	}
	return nil, errors.New("pengguna tidak ditemukan")
}

func (s *AppStore) CreateUser(ctx context.Context, u User) (*User, error) {
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	if _, err := s.GetUserByEmail(ctx, u.Email); err == nil {
		return nil, errors.New("email sudah terdaftar")
	}

	if u.ID == "" {
		u.ID = fmt.Sprintf("usr-%d", time.Now().UnixNano())
	}

	if s.fsClient != nil {
		if _, err := s.fsClient.Collection("users").Doc(u.ID).Set(ctx, u); err != nil {
			log.Printf("Firestore CreateUser fallback ke memory: %v", err)
		}
	}

	s.mu.Lock()
	s.users[u.Email] = u
	s.mu.Unlock()
	return &u, nil
}

func (s *AppStore) ListUsers(ctx context.Context) ([]User, error) {
	if s.fsClient != nil {
		iter := s.fsClient.Collection("users").Documents(ctx)
		out := make([]User, 0)
		var queryErr error
		for {
			doc, err := iter.Next()
			if err == iterator.Done {
				break
			}
			if err != nil {
				queryErr = err
				break
			}
			var u User
			if err := doc.DataTo(&u); err == nil {
				u.ID = doc.Ref.ID
				out = append(out, u)
			}
		}
		if queryErr == nil {
			return out, nil
		}
		log.Printf("Firestore ListUsers fallback ke memory: %v", queryErr)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u)
	}
	return out, nil
}

func (s *AppStore) GetCargoByID(ctx context.Context, cargoID string) (*Cargo, error) {
	if s.fsClient != nil {
		doc, err := s.fsClient.Collection("cargos").Doc(cargoID).Get(ctx)
		if err == nil {
			var c Cargo
			if err := doc.DataTo(&c); err == nil {
				c.ID = doc.Ref.ID
				return &c, nil
			}
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.cargos[cargoID]
	if !ok {
		return nil, errors.New("muatan tidak ditemukan")
	}
	copyC := c
	return &copyC, nil
}

func (s *AppStore) ListCargosPaginated(ctx context.Context, page, limit int) ([]Cargo, int, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	var allCargos []Cargo
	var err error

	if s.fsClient != nil {
		iter := s.fsClient.Collection("cargos").OrderBy("cargo_code", firestore.Desc).Documents(ctx)
		cargos := make([]Cargo, 0)
		var queryErr error
		for {
			doc, err := iter.Next()
			if err == iterator.Done {
				break
			}
			if err != nil {
				queryErr = err
				break
			}
			var item Cargo
			if err := doc.DataTo(&item); err == nil {
				item.ID = doc.Ref.ID
				cargos = append(cargos, item)
			}
		}
		if queryErr != nil {
			log.Printf("Firestore ListCargos fallback ke memory: %v", queryErr)
		} else {
			allCargos = cargos
		}
	}

	if allCargos == nil {
		s.mu.RLock()
		allCargos = make([]Cargo, 0, len(s.cargos))
		for _, c := range s.cargos {
			allCargos = append(allCargos, c)
		}
		s.mu.RUnlock()
	}

	total := len(allCargos)
	start := (page - 1) * limit
	if start >= total {
		return []Cargo{}, total, nil
	}
	end := start + limit
	if end > total {
		end = total
	}

	return allCargos[start:end], total, err
}

func (s *AppStore) CreateCargo(ctx context.Context, input Cargo) (*Cargo, error) {
	if s.fsClient != nil {
		docRef, _, err := s.fsClient.Collection("cargos").Add(ctx, input)
		if err == nil {
			input.ID = docRef.ID
			s.mu.Lock()
			s.cargos[input.ID] = input
			s.mu.Unlock()
			return &input, nil
		}
	}

	input.ID = fmt.Sprintf("JM-CRG-%d", time.Now().UnixNano()%100000)
	s.mu.Lock()
	s.cargos[input.ID] = input
	s.mu.Unlock()
	return &input, nil
}

func (s *AppStore) saveCargo(ctx context.Context, c Cargo) error {
	if s.fsClient != nil {
		if _, err := s.fsClient.Collection("cargos").Doc(c.ID).Set(ctx, c); err != nil {
			log.Printf("Firestore saveCargo fallback ke memory: %v", err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cargos[c.ID] = c
	return nil
}

func (s *AppStore) ReviewCargo(ctx context.Context, cargoID, nextStatus, reviewerName, note string) (*Cargo, error) {
	c, err := s.GetCargoByID(ctx, cargoID)
	if err != nil {
		return nil, err
	}
	if c.Status != StatusPendingReview && c.Status != StatusRejected {
		return nil, errors.New("hanya listing berstatus menunggu verifikasi atau ditolak yang dapat direview")
	}
	c.Status = nextStatus
	c.ReviewedBy = reviewerName
	c.ReviewedAt = time.Now().Format("02 Jan 2006, 15:04 WIB")
	c.ReviewNote = note
	if err := s.saveCargo(ctx, *c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *AppStore) ClaimCargo(ctx context.Context, cargoID, claimedByUserID string, req ClaimRequest) (*Cargo, error) {
	if strings.TrimSpace(req.DriverName) == "" || strings.TrimSpace(req.TruckPlate) == "" {
		return nil, errors.New("nama driver dan plat nomor kendaraan wajib diisi")
	}

	applyClaim := func(c *Cargo) error {
		if c.Status != StatusAvailable {
			return errors.New("muatan tidak dalam status tersedia di bursa")
		}
		c.Status = StatusClaimed
		c.CarrierName = req.CarrierName
		c.CarrierType = req.CarrierType
		c.ClaimedByUserID = claimedByUserID
		c.DriverName = strings.TrimSpace(req.DriverName)
		c.DriverPhone = strings.TrimSpace(req.DriverPhone)
		c.AssignedTruckType = req.TruckType
		c.TruckBrand = strings.TrimSpace(req.TruckBrand)
		c.TruckPlate = strings.ToUpper(strings.TrimSpace(req.TruckPlate))
		c.CurrentLocation = fmt.Sprintf("Menuju Lokasi Pengirim di %s", c.OriginCity)
		return nil
	}

	if s.fsClient != nil {
		docRef := s.fsClient.Collection("cargos").Doc(cargoID)
		var claimed Cargo
		err := s.fsClient.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
			doc, err := tx.Get(docRef)
			if err != nil {
				return errors.New("muatan tidak ditemukan")
			}
			if err := doc.DataTo(&claimed); err != nil {
				return err
			}
			claimed.ID = doc.Ref.ID
			if err := applyClaim(&claimed); err != nil {
				return err
			}
			return tx.Set(docRef, claimed)
		})
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.cargos[claimed.ID] = claimed
		s.mu.Unlock()
		return &claimed, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cargos[cargoID]
	if !ok {
		return nil, errors.New("muatan tidak ditemukan")
	}
	if err := applyClaim(&c); err != nil {
		return nil, err
	}
	s.cargos[cargoID] = c
	copyC := c
	return &copyC, nil
}

func (s *AppStore) ConfirmLoading(ctx context.Context, cargoID string, req ConfirmLoadingRequest) (*Cargo, error) {
	c, err := s.GetCargoByID(ctx, cargoID)
	if err != nil {
		return nil, err
	}
	if c.Status != StatusClaimed {
		return nil, errors.New("konfirmasi muat hanya dapat dilakukan untuk muatan yang sudah diambil")
	}
	if strings.TrimSpace(req.ShipperSignName) == "" || strings.TrimSpace(req.ShipperSignature) == "" {
		return nil, errors.New("nama dan tanda tangan digital perusahaan pengirim wajib diisi")
	}
	if strings.TrimSpace(req.CarrierSignName) == "" || strings.TrimSpace(req.CarrierSignature) == "" {
		return nil, errors.New("nama dan tanda tangan digital pihak truk wajib diisi")
	}

	nowStr := time.Now().Format("02 Jan 2006, 15:04 WIB")
	if c.WaybillNumber == "" {
		c.WaybillNumber = fmt.Sprintf("SJ/JM/%s/%04d", time.Now().Format("200601"), time.Now().UnixNano()%9000+1000)
	}
	c.Status = StatusLoadingConfirmed
	c.LoadedAt = nowStr
	c.CurrentLocation = fmt.Sprintf("Dalam Perjalanan: %s -> %s", c.OriginCity, c.DestinationCity)
	c.ShipperSignName = strings.TrimSpace(req.ShipperSignName)
	c.ShipperSignature = req.ShipperSignature
	c.CarrierSignName = strings.TrimSpace(req.CarrierSignName)
	c.CarrierSignature = req.CarrierSignature

	if err := s.saveCargo(ctx, *c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *AppStore) MarkArrived(ctx context.Context, cargoID string) (*Cargo, error) {
	c, err := s.GetCargoByID(ctx, cargoID)
	if err != nil {
		return nil, err
	}
	if c.Status != StatusLoadingConfirmed {
		return nil, errors.New("status tiba hanya dapat ditandai setelah muatan dikonfirmasi berangkat")
	}

	c.Status = StatusArrived
	c.ArrivedAt = time.Now().Format("02 Jan 2006, 15:04 WIB")
	c.CurrentLocation = fmt.Sprintf("Tiba di Lokasi Penerima (%s)", c.DestinationCity)

	if err := s.saveCargo(ctx, *c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *AppStore) ConfirmDelivery(ctx context.Context, cargoID string, req ConfirmDeliveryRequest) (*Cargo, error) {
	c, err := s.GetCargoByID(ctx, cargoID)
	if err != nil {
		return nil, err
	}
	if c.Status != StatusArrived {
		return nil, errors.New("konfirmasi TTD penerima hanya dapat dilakukan setelah truk berstatus tiba di tujuan")
	}
	if strings.TrimSpace(req.RecipientSignName) == "" {
		return nil, errors.New("nama penanda tangan dari perusahaan penerima wajib diisi")
	}
	if strings.TrimSpace(req.RecipientSignature) == "" {
		return nil, errors.New("tanda tangan digital perusahaan penerima wajib diisi")
	}

	c.Status = StatusDelivered
	c.DeliveredAt = time.Now().Format("02 Jan 2006, 15:04 WIB")
	c.CurrentLocation = fmt.Sprintf("Diterima di %s", c.DestinationCity)
	c.RecipientSignName = strings.TrimSpace(req.RecipientSignName)
	c.RecipientSignature = req.RecipientSignature

	if err := s.saveCargo(ctx, *c); err != nil {
		return nil, err
	}
	return c, nil
}

func generateJWT(u *User) (string, error) {
	claims := jwt.MapClaims{
		"sub":           u.ID,
		"email":         u.Email,
		"name":          u.Name,
		"role":          u.Role,
		"entity_type":   u.EntityType,
		"business_form": u.BusinessForm,
		"company_name":  u.CompanyName,
		"exp":           time.Now().Add(24 * time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func authMiddleware(store *AppStore, next http.HandlerFunc, allowedRoles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "Akses ditolak. Silakan login terlebih dahulu untuk mengakses data kargo.")
			return
		}
		tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
		token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, errors.New("metode tanda tangan token tidak valid")
			}
			return jwtSecret, nil
		})
		if err != nil || !token.Valid {
			writeError(w, http.StatusUnauthorized, "Sesi login tidak valid atau telah berakhir.")
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			writeError(w, http.StatusUnauthorized, "Klaim token tidak valid.")
			return
		}

		email, _ := claims["email"].(string)
		user, err := store.GetUserByEmail(r.Context(), email)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "Akun tidak ditemukan.")
			return
		}

		if len(allowedRoles) > 0 {
			permitted := false
			for _, role := range allowedRoles {
				if user.Role == role {
					permitted = true
					break
				}
			}
			if !permitted {
				writeError(w, http.StatusForbidden, "Role akun Anda tidak memiliki izin untuk aksi ini.")
				return
			}
		}

		ctx := context.WithValue(r.Context(), userContextKey, user)
		next(w, r.WithContext(ctx))
	}
}

// canUserAccessCargo membatasi visibilitas data kargo per peran dan kepemilikan entitas.
// canUserAccessCargo membatasi visibilitas data kargo per peran dan kepemilikan entitas.
func hasBusinessPrefix(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	return strings.HasPrefix(upper, "PT ") || strings.HasPrefix(upper, "PT.") ||
		strings.HasPrefix(upper, "CV ") || strings.HasPrefix(upper, "CV.") ||
		strings.HasPrefix(upper, "UD ") || strings.HasPrefix(upper, "UD.")
}

// canUserAccessCargo membatasi visibilitas data kargo per peran dan kepemilikan entitas.
func canUserAccessCargo(user *User, c Cargo) bool {
	if user == nil {
		return false
	}
	if user.Role == RoleAdminBroker {
		return true
	}

	isShipperNameMatch := user.EntityType == EntityPerseorangan &&
		strings.EqualFold(c.ShipperType, "Pribadi") &&
		strings.EqualFold(c.ShipperName, user.Name)
	isRecipientNameMatch := user.EntityType == EntityPerseorangan &&
		!hasBusinessPrefix(c.RecipientName) &&
		strings.EqualFold(c.RecipientName, user.Name)
	isShipperOrRecipient := c.CreatedByUserID == user.ID ||
		(user.CompanyName != "" && (strings.EqualFold(c.ShipperName, user.CompanyName) || strings.EqualFold(c.RecipientName, user.CompanyName))) ||
		isShipperNameMatch || isRecipientNameMatch

	if c.Status == StatusPendingReview || c.Status == StatusRejected {
		return user.Role == RoleOperatorPengirim && c.CreatedByUserID == user.ID
	}

	if c.Status == StatusAvailable {
		if user.Role == RoleOperatorTruk {
			return true
		}
		if user.Role == RoleOperatorPengirim {
			return isShipperOrRecipient
		}
		return false
	}

	// StatusClaimed, StatusLoadingConfirmed, StatusArrived, StatusDelivered: hanya pihak terkait
	if user.Role == RoleOperatorTruk {
		if user.EntityType == EntityBadanUsaha {
			return c.ClaimedByUserID == user.ID || (user.CompanyName != "" && strings.EqualFold(c.CarrierName, user.CompanyName))
		}
		return c.ClaimedByUserID == user.ID
	}

	if user.Role == RoleOperatorPengirim {
		return isShipperOrRecipient
	}

	return false
}

func canUserConfirmDelivery(user *User, c Cargo) bool {
	if user == nil || !canUserAccessCargo(user, c) {
		return false
	}
	if user.Role == RoleOperatorTruk {
		return c.ClaimedByUserID == user.ID
	}
	if user.Role == RoleOperatorPengirim {
		isRecipient := (user.CompanyName != "" && strings.EqualFold(c.RecipientName, user.CompanyName)) ||
			(user.EntityType == EntityPerseorangan && !hasBusinessPrefix(c.RecipientName) && strings.EqualFold(c.RecipientName, user.Name))
		isShipper := c.CreatedByUserID == user.ID ||
			(user.CompanyName != "" && strings.EqualFold(c.ShipperName, user.CompanyName)) ||
			(user.EntityType == EntityPerseorangan && strings.EqualFold(c.ShipperName, user.Name))
		return isRecipient && !isShipper
	}
	return false
}

// RateLimiter sederhana untuk mencegah bruteforce login/register
type RateLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	limit    int
	window   time.Duration
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		attempts: make(map[string][]time.Time),
		limit:    limit,
		window:   window,
	}
}

func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-rl.window)

	// Bersihkan attempt lama
	attempts := rl.attempts[key]
	validAttempts := make([]time.Time, 0, len(attempts))
	for _, t := range attempts {
		if t.After(cutoff) {
			validAttempts = append(validAttempts, t)
		}
	}

	// Cek limit
	if len(validAttempts) >= rl.limit {
		rl.attempts[key] = validAttempts
		return false
	}

	// Tambah attempt baru
	validAttempts = append(validAttempts, now)
	rl.attempts[key] = validAttempts
	return true
}

// Global rate limiters
var (
	loginRateLimiter    = NewRateLimiter(5, 15*time.Minute) // 5 percobaan per 15 menit
	registerRateLimiter = NewRateLimiter(3, 10*time.Minute) // 3 percobaan per 10 menit
)

func maxBodySize(next http.Handler, maxSize int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxSize)
		next.ServeHTTP(w, r)
	})
}

func requestTimeout(next http.Handler, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		r = r.WithContext(ctx)

		done := make(chan struct{})
		go func() {
			next.ServeHTTP(w, r)
			close(done)
		}()

		select {
		case <-done:
			// Request selesai normal
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				writeError(w, http.StatusRequestTimeout, "Request timeout. Silakan coba lagi.")
			}
		}
	})
}

func auditLog(action, userID, userEmail, resourceID, details string) {
	log.Printf("[AUDIT] %s | User: %s (%s) | Resource: %s | Details: %s",
		action, userEmail, userID, resourceID, details)
}

func newRouter(store *AppStore) http.Handler {
	mux := http.NewServeMux()

	// Endpoint publik untuk guest (hanya statistik umum, tanpa data kargo)
	mux.HandleFunc("GET /api/public/summary", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"platform":        "Jalur Muat",
			"active_trucks":   14850,
			"corridors_count": 514,
			"epod_rate":       "99.4%",
			"guest_note":      "Login untuk melihat daftar muatan aktif dan melakukan transaksi.",
		})
	})

	// Registrasi Pengguna (Pengirim Barang / Operator Truk; Perseorangan atau Badan Usaha CV/PT)
	mux.HandleFunc("POST /api/auth/register", func(w http.ResponseWriter, r *http.Request) {
		// Rate limiting berdasarkan IP address
		clientIP := r.RemoteAddr
		if !registerRateLimiter.Allow(clientIP) {
			writeError(w, http.StatusTooManyRequests, "Terlalu banyak percobaan registrasi. Silakan coba lagi dalam 10 menit.")
			return
		}

		var req RegisterRequest

		req.Name = strings.TrimSpace(req.Name)
		req.Email = strings.TrimSpace(req.Email)
		req.CompanyName = strings.TrimSpace(req.CompanyName)

		if req.Name == "" || req.Email == "" || len(req.Password) < 6 {
			writeError(w, http.StatusBadRequest, "Nama, email, dan password (min. 6 karakter) wajib diisi.")
			return
		}
		if req.Role != RoleOperatorPengirim && req.Role != RoleOperatorTruk {
			writeError(w, http.StatusBadRequest, "Role registrasi harus operator_pengirim atau operator_truk.")
			return
		}
		if req.EntityType != EntityPerseorangan && req.EntityType != EntityBadanUsaha {
			writeError(w, http.StatusBadRequest, "Tipe entitas harus perseorangan atau badan_usaha.")
			return
		}
		if req.EntityType == EntityBadanUsaha {
			if req.BusinessForm != "CV" && req.BusinessForm != "PT" {
				req.BusinessForm = "PT"
			}
			if req.CompanyName == "" {
				writeError(w, http.StatusBadRequest, "Nama badan usaha (CV/PT) wajib diisi.")
				return
			}
			if strings.EqualFold(req.CompanyName, "Mandiri") {
				writeError(w, http.StatusBadRequest, "Nama badan usaha tidak boleh menggunakan kata 'Mandiri'.")
				return
			}
			existingUsers, _ := store.ListUsers(r.Context())
			for _, eu := range existingUsers {
				if eu.EntityType == EntityBadanUsaha && strings.EqualFold(strings.TrimSpace(eu.CompanyName), req.CompanyName) {
					writeError(w, http.StatusConflict, "Nama badan usaha (CV/PT) sudah terdaftar di sistem.")
					return
				}
			}
		} else {
			if hasBusinessPrefix(req.Name) {
				writeError(w, http.StatusBadRequest, "Akun perseorangan tidak boleh menggunakan nama badan usaha (PT/CV/UD).")
				return
			}
			existingUsers, _ := store.ListUsers(r.Context())
			for _, eu := range existingUsers {
				if eu.EntityType == EntityBadanUsaha && strings.EqualFold(strings.TrimSpace(eu.CompanyName), req.Name) {
					writeError(w, http.StatusConflict, "Nama tersebut sudah terdaftar sebagai badan usaha di sistem.")
					return
				}
			}
			req.BusinessForm = "Mandiri"
			if req.Role == RoleOperatorTruk {
				req.CompanyName = "Mandiri"
			} else {
				req.CompanyName = req.Name
			}
		}

		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Gagal mengenkripsi kata sandi.")
			return
		}

		newUser := User{
			Name:         req.Name,
			Email:        req.Email,
			Phone:        req.Phone,
			PasswordHash: string(hash),
			Role:         req.Role,
			EntityType:   req.EntityType,
			BusinessForm: req.BusinessForm,
			CompanyName:  req.CompanyName,
			CreatedAt:    time.Now().Format(time.RFC3339),
		}

		created, err := store.CreateUser(r.Context(), newUser)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}

		token, err := generateJWT(created)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Gagal membuat token autentikasi.")
			return
		}

		writeJSON(w, http.StatusCreated, AuthResponse{Token: token, User: *created})
	})

	// Login Pengguna (mendukung pemilihan mode operator mandiri vs perusahaan untuk operator_truk)
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		// Rate limiting berdasarkan IP address
		clientIP := r.RemoteAddr
		if !loginRateLimiter.Allow(clientIP) {
			writeError(w, http.StatusTooManyRequests, "Terlalu banyak percobaan login. Silakan coba lagi dalam 15 menit.")
			return
		}

		var req LoginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "Format data login tidak valid.")
			return
		}

		user, err := store.GetUserByEmail(r.Context(), req.Email)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "Email atau kata sandi salah.")
			return
		}

		if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
			writeError(w, http.StatusUnauthorized, "Email atau kata sandi salah.")
			return
		}

		if req.LoginMode != "" {
			if user.Role != RoleOperatorTruk {
				writeError(w, http.StatusForbidden, "Mode login Mandiri/Perusahaan hanya berlaku untuk akun Operator Truk. Pilih 'Umum / Semua Role'.")
				return
			}
			if req.LoginMode == "mandiri" && user.EntityType != EntityPerseorangan {
				writeError(w, http.StatusForbidden, "Akun ini terdaftar sebagai Perusahaan/Badan Usaha. Silakan pilih mode login Perusahaan.")
				return
			}
			if req.LoginMode == "perusahaan" && user.EntityType != EntityBadanUsaha {
				writeError(w, http.StatusForbidden, "Akun ini terdaftar sebagai Operator Mandiri. Silakan pilih mode login Operator Mandiri.")
				return
			}
		}

		token, err := generateJWT(user)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Gagal membuat token sesi.")
			return
		}

		writeJSON(w, http.StatusOK, AuthResponse{Token: token, User: *user})
	})

	// Cek Profil Sesi Aktif
	mux.HandleFunc("GET /api/auth/me", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		writeJSON(w, http.StatusOK, user)
	}))

	// Daftar Pengguna (Khusus Admin Perusahaan Broker)
	mux.HandleFunc("GET /api/users", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		users, err := store.ListUsers(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Gagal mengambil daftar pengguna.")
			return
		}
		writeJSON(w, http.StatusOK, users)
	}, RoleAdminBroker))

	// Daftar Muatan (Terfilter ketat sesuai role, perusahaan ekspedisi/mandiri, pengirim & penerima)
	mux.HandleFunc("GET /api/cargos", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)

		// Parse pagination params
		page := 1
		limit := 50
		if p := r.URL.Query().Get("page"); p != "" {
			if v, err := strconv.Atoi(p); err == nil && v > 0 {
				page = v
			}
		}
		if l := r.URL.Query().Get("limit"); l != "" {
			if v, err := strconv.Atoi(l); err == nil && v > 0 && v <= 100 {
				limit = v
			}
		}

		cargos, total, err := store.ListCargosPaginated(r.Context(), page, limit)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}

		// Filter by visibility
		visible := make([]Cargo, 0, len(cargos))
		for _, c := range cargos {
			if canUserAccessCargo(user, c) {
				visible = append(visible, c)
			}
		}

		totalPages := (total + limit - 1) / limit
		writeJSON(w, http.StatusOK, PaginatedResponse{
			Data:       visible,
			Page:       page,
			Limit:      limit,
			Total:      total,
			TotalPages: totalPages,
		})
	}))

	// Pasang Muatan Baru: operator_pengirim masuk ke pending_review, admin_broker langsung available
	mux.HandleFunc("POST /api/cargos", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		var input Cargo
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "Format data muatan tidak valid.")
			return
		}

		// Bersihkan seluruh field sistem/status/TTD agar tidak bisa diinjeksi dari request body
		input.ID = ""
		input.ReviewNote = ""
		input.ReviewedBy = ""
		input.ReviewedAt = ""
		input.CarrierName = ""
		input.CarrierType = ""
		input.ClaimedByUserID = ""
		input.DriverName = ""
		input.DriverPhone = ""
		input.TruckBrand = ""
		input.TruckPlate = ""
		input.AssignedTruckType = ""
		input.WaybillNumber = ""
		input.LoadedAt = ""
		input.ShipperSignName = ""
		input.ShipperSignature = ""
		input.CarrierSignName = ""
		input.CarrierSignature = ""
		input.RecipientSignName = ""
		input.RecipientSignature = ""
		input.ArrivedAt = ""
		input.DeliveredAt = ""
		input.CurrentLocation = ""

		if strings.TrimSpace(user.CompanyName) != "" {
			input.ShipperName = user.CompanyName
		} else {
			input.ShipperName = user.Name
		}

		if strings.TrimSpace(input.OriginCity) == "" || strings.TrimSpace(input.DestinationCity) == "" || strings.TrimSpace(input.CargoItems) == "" {
			writeError(w, http.StatusBadRequest, "Kota asal, tujuan, dan isi muatan wajib diisi.")
			return
		}
		if strings.TrimSpace(input.RecipientName) != "" && strings.EqualFold(strings.TrimSpace(input.ShipperName), strings.TrimSpace(input.RecipientName)) {
			writeError(w, http.StatusBadRequest, "Perusahaan atau pihak penerima tidak boleh sama dengan pengirim.")
			return
		}
		if input.WeightTons <= 0 || input.RateIDR <= 0 {
			writeError(w, http.StatusBadRequest, "Estimasi berat (ton) dan tarif ongkos (Rp) harus lebih dari 0.")
			return
		}

		input.CargoCode = fmt.Sprintf("CRG-2026-%04d", time.Now().UnixNano()%9000+1000)
		if user.Role == RoleOperatorPengirim {
			input.Status = StatusPendingReview
		} else {
			input.Status = StatusAvailable
			input.ReviewedBy = user.Name
			input.ReviewedAt = time.Now().Format("02 Jan 2006, 15:04 WIB")
		}
		input.CreatedByUserID = user.ID
		if user.Role == RoleAdminBroker && (input.ShipperType == "Perusahaan" || input.ShipperType == "Pribadi") {
		} else if user.EntityType == EntityBadanUsaha {
			input.ShipperType = "Perusahaan"
		} else {
			input.ShipperType = "Pribadi"
		}
		if input.CargoNotes == "" {
			input.CargoNotes = "Pastikan surat jalan ditandatangani perusahaan pengirim, pihak truk, dan penerima."
		}
		if input.DeadlineArrival == "" {
			input.DeadlineArrival = input.EstimatedArrival
		}

		created, err := store.CreateCargo(r.Context(), input)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Gagal menyimpan muatan baru.")
			return
		}
		writeJSON(w, http.StatusCreated, created)
	}, RoleAdminBroker, RoleOperatorPengirim))

	mux.HandleFunc("POST /api/cargos/{id}/approve", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		cargoID := r.PathValue("id")
		var req ReviewRequest
		_ = json.NewDecoder(r.Body).Decode(&req)

		updated, err := store.ReviewCargo(r.Context(), cargoID, StatusAvailable, user.Name, req.Note)
		if err != nil {
			if strings.Contains(err.Error(), "tidak ditemukan") {
				writeError(w, http.StatusNotFound, err.Error())
			} else {
				writeError(w, http.StatusBadRequest, err.Error())
			}
			return
		}

		auditLog("CARGO_APPROVED", user.ID, user.Email, cargoID, fmt.Sprintf("Reviewer: %s", user.Name))

		writeJSON(w, http.StatusOK, updated)
	}, RoleAdminBroker))

	mux.HandleFunc("POST /api/cargos/{id}/reject", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		cargoID := r.PathValue("id")
		var req ReviewRequest
		_ = json.NewDecoder(r.Body).Decode(&req)

		if strings.TrimSpace(req.Note) == "" {
			req.Note = "Data muatan belum lengkap / tidak sesuai ketentuan broker."
		}

		updated, err := store.ReviewCargo(r.Context(), cargoID, StatusRejected, user.Name, req.Note)
		if err != nil {
			if strings.Contains(err.Error(), "tidak ditemukan") {
				writeError(w, http.StatusNotFound, err.Error())
			} else {
				writeError(w, http.StatusBadRequest, err.Error())
			}
			return
		}

		auditLog("CARGO_REJECTED", user.ID, user.Email, cargoID, fmt.Sprintf("Reason: %s", req.Note))

		writeJSON(w, http.StatusOK, updated)
	}, RoleAdminBroker))

	mux.HandleFunc("POST /api/cargos/{id}/claim", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		cargoID := r.PathValue("id")
		var req ClaimRequest

		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "Format data klaim tidak valid.")
			return
		}

		if user.EntityType == EntityBadanUsaha {
			req.CarrierType = "Perusahaan"
			if strings.TrimSpace(user.CompanyName) != "" {
				req.CarrierName = user.CompanyName
			} else {
				req.CarrierName = user.Name
			}
		} else {
			req.CarrierType = "Mandiri"
			req.CarrierName = "Mandiri"
		}

		if strings.TrimSpace(req.DriverName) == "" {
			req.DriverName = user.Name
		}

		updated, err := store.ClaimCargo(r.Context(), cargoID, user.ID, req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		auditLog("CARGO_CLAIMED", user.ID, user.Email, cargoID,
			fmt.Sprintf("Carrier: %s, Driver: %s, Plate: %s", req.CarrierName, req.DriverName, req.TruckPlate))

		writeJSON(w, http.StatusOK, updated)
	}, RoleOperatorTruk))

	// Konfirmasi Muat Selesai di Tempat Pengirim -> Terbitkan Surat Jalan (Khusus Operator Truk pemilik muatan)
	mux.HandleFunc("POST /api/cargos/{id}/confirm-loading", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		cargoID := r.PathValue("id")
		existing, err := store.GetCargoByID(r.Context(), cargoID)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if !canUserAccessCargo(user, *existing) {
			writeError(w, http.StatusForbidden, "Anda tidak memiliki izin untuk mengkonfirmasi muatan armada lain.")
			return
		}

		var req ConfirmLoadingRequest
		_ = json.NewDecoder(r.Body).Decode(&req)

		updated, err := store.ConfirmLoading(r.Context(), cargoID, req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, updated)
	}, RoleOperatorTruk))

	// Konfirmasi Barang Sampai & TTD Perusahaan Penerima (Admin Broker, Operator Truk terkait, Pengirim/Penerima terkait)
	mux.HandleFunc("POST /api/cargos/{id}/confirm-delivery", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		cargoID := r.PathValue("id")

		existing, err := store.GetCargoByID(r.Context(), cargoID)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}

		if !canUserConfirmDelivery(user, *existing) {
			writeError(w, http.StatusForbidden, "Hanya pihak penerima atau armada pembawa yang dapat mengesahkan TTD penerima.")
			return
		}

		var req ConfirmDeliveryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "Format data konfirmasi penerima tidak valid.")
			return
		}

		if strings.TrimSpace(req.RecipientSignName) == "" || strings.TrimSpace(req.RecipientSignature) == "" {
			writeError(w, http.StatusBadRequest, "Nama dan tanda tangan digital dari perusahaan penerima wajib diisi.")
			return
		}

		updated, err := store.ConfirmDelivery(r.Context(), cargoID, req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		auditLog("DELIVERY_CONFIRMED", user.ID, user.Email, cargoID,
			fmt.Sprintf("Recipient: %s", req.RecipientSignName))

		writeJSON(w, http.StatusOK, updated)
	}, RoleOperatorTruk, RoleOperatorPengirim))

	// Tandai truk sudah tiba di lokasi penerima -> menunggu TTD penerima
	// Tandai truk sudah tiba di lokasi penerima -> menunggu TTD penerima
	mux.HandleFunc("POST /api/cargos/{id}/arrive", authMiddleware(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userContextKey).(*User)
		cargoID := r.PathValue("id")
		existing, err := store.GetCargoByID(r.Context(), cargoID)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if !canUserAccessCargo(user, *existing) {
			writeError(w, http.StatusForbidden, "Anda tidak memiliki izin untuk memperbarui status pengiriman ini.")
			return
		}

		updated, err := store.MarkArrived(r.Context(), cargoID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, updated)
	}, RoleOperatorTruk))

	return withCORS(mux)
}

func main() {
	jwtSecret = []byte(getEnvRequired("JWT_SECRET"))
	if len(jwtSecret) < 8 {
		log.Fatal("FATAL: JWT_SECRET minimal 8 karakter untuk keamanan yang memadai.")
	}

	ctx := context.Background()
	store := NewAppStore(ctx)
	if store.fsClient != nil {
		defer store.fsClient.Close()
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	const maxRequestBodySize = 1 << 20 // 1 MB
	const requestTimeoutDuration = 30 * time.Second

	log.Printf("Server Go berjalan pada http://localhost:%s", port)

	handler := maxBodySize(newRouter(store), maxRequestBodySize)
	handler = requestTimeout(handler, requestTimeoutDuration)

	log.Fatal(http.ListenAndServe(":"+port, handler))
}

package main

import (
	"context"
	"log"

	firebase "firebase.google.com/go/v4"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
)

type Cargo struct {
	CargoCode          string  `firestore:"cargo_code"`
	ShipperName        string  `firestore:"shipper_name"`
	ShipperType        string  `firestore:"shipper_type"`
	RecipientName      string  `firestore:"recipient_name"`
	OriginCity         string  `firestore:"origin_city"`
	OriginAddress      string  `firestore:"origin_address"`
	DestinationCity    string  `firestore:"destination_city"`
	DestinationAddress string  `firestore:"destination_address"`
	CargoItems         string  `firestore:"cargo_items"`
	CargoNotes         string  `firestore:"cargo_notes"`
	WeightTons         float64 `firestore:"weight_tons"`
	VolumeCbm          float64 `firestore:"volume_cbm"`
	Dimensions         string  `firestore:"dimensions"`
	TruckType          string  `firestore:"truck_type"`
	LoadingSchedule    string  `firestore:"loading_schedule"`
	EstimatedArrival   string  `firestore:"estimated_arrival"`
	DeadlineArrival    string  `firestore:"deadline_arrival"`
	RateIDR            int64   `firestore:"rate_idr"`
	Status             string  `firestore:"status"`
	ReviewNote         string  `firestore:"review_note"`
	ReviewedBy         string  `firestore:"reviewed_by"`
	ReviewedAt         string  `firestore:"reviewed_at"`
	CarrierName        string  `firestore:"carrier_name"`
	CarrierType        string  `firestore:"carrier_type"`
	ClaimedByUserID    string  `firestore:"claimed_by_user_id"`
	DriverName         string  `firestore:"driver_name"`
	DriverPhone        string  `firestore:"driver_phone"`
	TruckBrand         string  `firestore:"truck_brand"`
	TruckPlate         string  `firestore:"truck_plate"`
	AssignedTruckType  string  `firestore:"assigned_truck_type"`
	WaybillNumber      string  `firestore:"waybill_number"`
	LoadedAt           string  `firestore:"loaded_at"`
	ShipperSignName    string  `firestore:"shipper_sign_name"`
	ShipperSignature   string  `firestore:"shipper_signature"`
	CarrierSignName    string  `firestore:"carrier_sign_name"`
	CarrierSignature   string  `firestore:"carrier_signature"`
	RecipientSignName  string  `firestore:"recipient_sign_name"`
	RecipientSignature string  `firestore:"recipient_signature"`
	ArrivedAt          string  `firestore:"arrived_at"`
	CurrentLocation    string  `firestore:"current_location"`
	DeliveredAt        string  `firestore:"delivered_at"`
	CreatedByUserID    string  `firestore:"created_by_user_id"`
}

func clearCargosCollection(ctx context.Context, client interface {
	Collection(string) *firebase.App
}) {
}

func main() {
	ctx := context.Background()
	opt := option.WithCredentialsFile("serviceAccountKey.json")

	app, err := firebase.NewApp(ctx, nil, opt)
	if err != nil {
		log.Fatalf("Gagal menginisiasi Firebase: %v", err)
	}

	client, err := app.Firestore(ctx)
	if err != nil {
		log.Fatalf("Gagal menghubungkan Firestore: %v", err)
	}
	defer client.Close()

	// 1. Hapus seluruh dokumen lama pada koleksi "cargos"
	iter := client.Collection("cargos").Documents(ctx)
	deleteBatch := client.Batch()
	deletedCount := 0

	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			log.Fatalf("Gagal membaca koleksi cargos: %v", err)
		}

		deleteBatch.Delete(doc.Ref)
		deletedCount++

		if deletedCount%400 == 0 {
			if _, err := deleteBatch.Commit(ctx); err != nil {
				log.Fatalf("Gagal menghapus batch dokumen lama: %v", err)
			}
			deleteBatch = client.Batch()
		}
	}

	if deletedCount%400 != 0 {
		if _, err := deleteBatch.Commit(ctx); err != nil {
			log.Fatalf("Gagal menghapus sisa dokumen lama: %v", err)
		}
	}
	log.Printf("Berhasil menghapus %d data muatan lama di Firestore.", deletedCount)

	// 2. Kosongkan slice ini atau isi data muatan baru sesuai kebutuhan
	initialCargos := []Cargo{}

	if len(initialCargos) == 0 {
		log.Println("Tidak ada data muatan baru untuk di-seed (koleksi cargos kini kosong).")
		return
	}

	insertBatch := client.Batch()
	for _, cargo := range initialCargos {
		docRef := client.Collection("cargos").NewDoc()
		insertBatch.Set(docRef, cargo)
	}

	if _, err := insertBatch.Commit(ctx); err != nil {
		log.Fatalf("Gagal menyimpan data baru ke Firestore: %v", err)
	}

	log.Printf("Berhasil mengisi koleksi cargos dengan %d data muatan.", len(initialCargos))
}

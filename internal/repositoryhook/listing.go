package repositoryhook

import "gorm.io/gorm"

// An expired send can be reclaimed by the delivery worker.
const expiredDeliveryLease = "state = 'sending' AND lease_until <= ?"

// DeliveryListing exposes the current queue state without changing the stored
// attempt or including the lease, destination, or payload.
func DeliveryListing(db *gorm.DB, nowUnix int64) *gorm.DB {
	return db.Model(&Delivery{}).Select(
		"id, source_repository_id AS repository_id, created_at, "+
			"CASE WHEN "+expiredDeliveryLease+" THEN 'queued' ELSE state END AS state",
		nowUnix,
	)
}

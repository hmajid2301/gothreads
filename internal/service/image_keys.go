package service

import (
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

var ImagePrefixes = []string{"items/", "outfit-photos/", "outfit-days/"}

func ItemImageKey(userID uuid.UUID, ext string) string {
	return fmt.Sprintf("items/%s/%s%s", userID, uuid.Must(uuid.NewV7()), ext)
}

func ItemPhotoKey(userID, itemID uuid.UUID, ext string) string {
	return fmt.Sprintf("items/%s/photos/%s/%s%s", userID, itemID, uuid.Must(uuid.NewV7()), ext)
}

func FitPhotoKey(userID, itemID uuid.UUID, ext string) string {
	return fmt.Sprintf("items/%s/fit/%s/%s%s", userID, itemID, uuid.Must(uuid.NewV7()), ext)
}

func FitGuideKey(userID uuid.UUID, ext string) string {
	return fmt.Sprintf("items/%s/fit-guides/%s%s", userID, uuid.Must(uuid.NewV7()), ext)
}

func RepairPhotoKey(userID, repairID uuid.UUID, ext string) string {
	return fmt.Sprintf("items/%s/repairs/%s/%s%s", userID, repairID, uuid.Must(uuid.NewV7()), ext)
}

func OutfitPhotoKey(outfitID uuid.UUID, ext string) string {
	return fmt.Sprintf("outfit-photos/%s/%s%s", outfitID, uuid.Must(uuid.NewV7()), ext)
}

func CalendarPhotoKey(day time.Time, ext string) string {
	return fmt.Sprintf("outfit-days/%s/%s%s", day.Format(time.DateOnly), uuid.Must(uuid.NewV7()), ext)
}

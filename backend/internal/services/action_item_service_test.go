package services

import (
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

func TestActionItems_SaveParseToggle(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.ActionItem{}); err != nil {
		t.Fatal(err)
	}
	svc := NewMeetingService(db)

	user := models.User{Username: "actionuser", OrgID: 1, Role: "member"}
	db.Create(&user)
	meeting, _ := svc.CreateMeeting("T", "D", time.Now(), time.Now(), user.ID)

	items := []string{
		"Viec: nghiem thu tang 3 | Nguoi phu trach: Tuan | Han: 20/09",
		"dong viec tu do khong cau truc",
	}
	saved, err := svc.SyncActionItems(meeting.ID, user.ID, items)
	if err != nil {
		t.Fatalf("SyncActionItems: %v", err)
	}
	if len(saved) != 2 {
		t.Fatalf("want 2 items, got %d", len(saved))
	}
	if saved[0].Text != "nghiem thu tang 3" || saved[0].Assignee != "Tuan" || saved[0].Due != "20/09" {
		t.Fatalf("parsed = %+v", saved[0])
	}
	if saved[1].Text != "dong viec tu do khong cau truc" || saved[1].Assignee != "Chưa rõ" {
		t.Fatalf("plain line = %+v", saved[1])
	}

	got, err := svc.GetActionItems(meeting.ID, user.ID, 1, "member")
	if err != nil || len(got) != 2 {
		t.Fatalf("GetActionItems = %+v, err %v", got, err)
	}

	if err := svc.ToggleActionItemDone(saved[0].ID, user.ID, 1, "member", true); err != nil {
		t.Fatalf("Toggle: %v", err)
	}
	got2, _ := svc.GetActionItems(meeting.ID, user.ID, 1, "member")
	if !got2[0].Done {
		t.Fatal("item phai Done sau toggle")
	}

	if err := svc.ToggleActionItemDone(saved[1].ID, 9999, 1, "member", true); err == nil {
		t.Fatal("toggle meeting cua user khac phai loi scope")
	}

	resaved, err := svc.SyncActionItems(meeting.ID, user.ID, items[:1])
	if err != nil || len(resaved) != 1 {
		t.Fatalf("resync = %+v, err %v", resaved, err)
	}
}

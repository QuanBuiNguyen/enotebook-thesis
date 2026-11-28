package services

import (
	"testing"

	"cohere-stt-backend/internal/models"
)

func TestSummaryTemplateCRUD(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.SummaryTemplate{}); err != nil {
		t.Fatal(err)
	}
	svc := NewSummaryTemplateService(db)

	created, err := svc.Create(1, "Bien ban giao ban", "Tom tat gom quyet dinh va viec can lam")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := svc.Create(1, "  ", "prompt"); err == nil {
		t.Fatal("ten rong phai bao loi")
	}

	got, err := svc.GetForUser(1)
	if err != nil || len(got) != 1 || got[0].ID != created.ID {
		t.Fatalf("GetForUser = %+v, err %v", got, err)
	}

	updated, err := svc.Update(created.ID, 1, "Ten moi", "Prompt moi")
	if err != nil || updated.Name != "Ten moi" {
		t.Fatalf("Update = %+v, err %v", updated, err)
	}

	if _, err := svc.Update(created.ID, 999, "X", "Y"); err == nil {
		t.Fatal("sua template cua user khac phai loi")
	}

	def, err := svc.GetDefault(1)
	if err != nil || !def.IsDefault {
		t.Fatalf("GetDefault phai seed template mac dinh, got %+v err %v", def, err)
	}
	if err := svc.SetDefault(created.ID, 1); err != nil {
		t.Fatalf("SetDefault: %v", err)
	}
	def2, _ := svc.GetDefault(1)
	if def2.ID != created.ID {
		t.Fatalf("default sau SetDefault = %d, want %d", def2.ID, created.ID)
	}

	if err := svc.Delete(created.ID, 1); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	rest, _ := svc.GetForUser(1)
	for _, r := range rest {
		if r.ID == created.ID {
			t.Fatal("template da xoa van con")
		}
	}
}

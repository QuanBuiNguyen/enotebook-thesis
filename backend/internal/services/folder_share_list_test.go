package services

import (
	"testing"

	"cohere-stt-backend/internal/models"
)

// W12 (bước 4) — liệt kê thư mục NGƯỜI KHÁC chia sẻ cho tôi.
//
// Vì sao cần lớp này: giao diện phải gắn nhãn "được chia sẻ với tôi, quyền gì, của ai". Nếu hàm
// này trả sai (trả thư mục khác tổ chức, hoặc coi dữ liệu bẩn là một mức quyền) thì giao diện
// nói sai về quyền — chỗ nguy hiểm nhất là báo "sửa được" cho người thực ra chỉ được xem.
//
// Dùng lại fixture `newShareFixture` của W12p4: nó đã dựng sẵn chủ thư mục (tổ chức 1), người
// được chia sẻ (tổ chức 1), người NGOÀI tổ chức (tổ chức 2), admin, một thư mục và một cuộc họp
// nằm trong thư mục đó — đúng các vai cần cho việc kiểm tra phạm vi.

func TestListFoldersSharedWithMe_ReturnsFolderOwnerAndPermission(t *testing.T) {
	f := newShareFixture(t)

	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ thư mục: %v", err)
	}

	views, err := f.svc.ListFoldersSharedWithMe(f.viewer.ID, f.viewer.OrgID)
	if err != nil {
		t.Fatalf("liệt kê thư mục được chia sẻ: %v", err)
	}
	if len(views) != 1 {
		t.Fatalf("phải thấy đúng 1 thư mục được chia sẻ, nhận %d", len(views))
	}
	got := views[0]
	if got.ID != f.folder.ID {
		t.Fatalf("sai thư mục: %d ≠ %d", got.ID, f.folder.ID)
	}
	if got.Permission != "view" {
		t.Fatalf("mức quyền phải là view, nhận %q", got.Permission)
	}
	if got.OwnerUsername != f.owner.Username {
		t.Fatalf("phải nói rõ chủ thư mục là %q, nhận %q", f.owner.Username, got.OwnerUsername)
	}
	if got.MeetingCount != 1 {
		t.Fatalf("người được chia sẻ phải thấy 1 cuộc họp trong thư mục, nhận %d", got.MeetingCount)
	}

	// Đây là danh sách "được chia sẻ cho TÔI": chủ thư mục không được thấy thư mục của chính mình
	// trong đó (nếu không, giao diện sẽ hiện trùng ở cả hai khối).
	ownerView, err := f.svc.ListFoldersSharedWithMe(f.owner.ID, f.owner.OrgID)
	if err != nil {
		t.Fatalf("liệt kê cho chủ thư mục: %v", err)
	}
	if len(ownerView) != 0 {
		t.Fatalf("chủ thư mục không được thấy thư mục của mình ở mục 'được chia sẻ', nhận %d", len(ownerView))
	}
}

// Dữ liệu lạc: chia sẻ KHÁC tổ chức và mức quyền rác phải bị bỏ qua, không được đưa lên giao diện.
func TestListFoldersSharedWithMe_IgnoresForeignOrgAndBadPermission(t *testing.T) {
	f := newShareFixture(t)
	db := f.svc.GetDB()

	// Thư mục của tổ chức KHÁC, nhưng có dòng chia sẻ cho người nhận (giả lập dữ liệu lịch sử).
	foreignFolder := models.Folder{UserID: f.other.ID, OrgID: f.other.OrgID, Name: "Thư mục ngoài tổ chức"}
	if err := db.Create(&foreignFolder).Error; err != nil {
		t.Fatalf("tạo thư mục ngoài tổ chức: %v", err)
	}
	if err := db.Create(&models.FolderShare{FolderID: foreignFolder.ID, UserID: f.viewer.ID,
		Permission: "view", GrantedBy: f.other.ID}).Error; err != nil {
		t.Fatalf("tạo dòng chia sẻ ngoài tổ chức: %v", err)
	}

	// Mức quyền rác trên thư mục hợp lệ.
	if err := db.Create(&models.FolderShare{FolderID: f.folder.ID, UserID: f.viewer.ID,
		Permission: "toan-quyen", GrantedBy: f.owner.ID}).Error; err != nil {
		t.Fatalf("tạo dòng chia sẻ mức rác: %v", err)
	}

	views, err := f.svc.ListFoldersSharedWithMe(f.viewer.ID, f.viewer.OrgID)
	if err != nil {
		t.Fatalf("liệt kê: %v", err)
	}
	if len(views) != 0 {
		t.Fatalf("phải bỏ qua cả thư mục khác tổ chức lẫn mức quyền rác, nhận %d dòng", len(views))
	}
}

// Dòng chia sẻ mồ côi (thư mục đã bị xoá) không được làm hỏng cả danh sách.
func TestListFoldersSharedWithMe_SkipsOrphanShares(t *testing.T) {
	f := newShareFixture(t)
	db := f.svc.GetDB()

	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "edit"); err != nil {
		t.Fatalf("chia sẻ: %v", err)
	}
	// Xoá thẳng dòng thư mục để lại dòng chia sẻ mồ côi (giả lập dữ liệu lịch sử).
	if err := db.Delete(&models.Folder{}, f.folder.ID).Error; err != nil {
		t.Fatalf("xoá thư mục: %v", err)
	}

	views, err := f.svc.ListFoldersSharedWithMe(f.viewer.ID, f.viewer.OrgID)
	if err != nil {
		t.Fatalf("phải bỏ qua dòng mồ côi chứ không lỗi, nhận: %v", err)
	}
	if len(views) != 0 {
		t.Fatalf("thư mục đã xoá không được xuất hiện, nhận %d", len(views))
	}
}

// Thu hồi xong thì thư mục biến mất khỏi danh sách ngay (không có bộ nhớ đệm).
func TestListFoldersSharedWithMe_RevokeTakesEffectImmediately(t *testing.T) {
	f := newShareFixture(t)

	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ: %v", err)
	}
	if views, err := f.svc.ListFoldersSharedWithMe(f.viewer.ID, f.viewer.OrgID); err != nil || len(views) != 1 {
		t.Fatalf("điều kiện đầu: phải thấy 1 thư mục (err=%v, nhận %d)", err, len(views))
	}

	removed, err := f.svc.RevokeFolderShare(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID)
	if err != nil || !removed {
		t.Fatalf("thu hồi: removed=%v err=%v", removed, err)
	}
	if views, _ := f.svc.ListFoldersSharedWithMe(f.viewer.ID, f.viewer.OrgID); len(views) != 0 {
		t.Fatalf("thu hồi rồi mà vẫn còn trong danh sách, nhận %d", len(views))
	}
}

// Danh sách người để CHỌN khi chia sẻ: chỉ trong tổ chức (đây là danh sách gợi ý, không phải
// danh sách quyền — việc cấp quyền vẫn do ShareFolder kiểm tra lại).
func TestListSharingCandidates_SameOrgOnly(t *testing.T) {
	f := newShareFixture(t)

	candidates, err := f.svc.ListSharingCandidates(f.owner.OrgID)
	if err != nil {
		t.Fatalf("liệt kê người để chia sẻ: %v", err)
	}
	for _, user := range candidates {
		if user.OrgID != f.owner.OrgID {
			t.Fatalf("danh sách chọn chia sẻ lọt người ngoài tổ chức: %s (org %d)", user.Username, user.OrgID)
		}
	}
	// DB test dùng chung cả gói nên KHÔNG được đếm tổng số người (các ca khác cũng tạo người
	// trong tổ chức 1). Khẳng định theo đúng tên của fixture, và khẳng định người NGOÀI tổ chức
	// không lọt vào danh sách.
	seen := map[string]bool{}
	for _, user := range candidates {
		seen[user.Username] = true
	}
	for _, want := range []string{f.owner.Username, f.viewer.Username, f.admin.Username} {
		if !seen[want] {
			t.Fatalf("thiếu %q trong danh sách chọn chia sẻ", want)
		}
	}
	if seen[f.other.Username] {
		t.Fatalf("người ngoài tổ chức %q không được có trong danh sách chọn", f.other.Username)
	}
}

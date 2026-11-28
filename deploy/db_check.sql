-- Kiểm tra toàn vẹn CSDL E-Notebook (CHỈ ĐỌC — không câu lệnh nào ghi).
-- Dùng kèm deploy/db_check.sh.
--
-- Vì sao cần: máy chủ và image backend đều không có sẵn sqlite3 (image là Alpine chỉ
-- chứa nhị phân ứng dụng), còn cài vào máy chủ thì cần quyền sudo. Cách ở đây chạy một
-- container dùng-một-lần từ chính image backend, cài sqlite3 trong lớp tạm đó rồi mở
-- volume ở chế độ chỉ đọc. Không thay đổi gì trên máy chủ.

.print '=== E-Notebook · kiểm CSDL (chỉ đọc) ==='

.print '-- toàn vẹn trang dữ liệu (kỳ vọng: ok)'
pragma integrity_check;

.print '-- vi phạm khoá ngoại (kỳ vọng: rỗng)'
pragma foreign_key_check;

.print '-- số lượng bản ghi chính'
select 'meetings' as muc, count(*) as so_luong from meetings
union all select 'trong_thung_rac', count(*) from meetings where deleted_at is not null
union all select 'files', count(*) from files
union all select 'transcripts', count(*) from transcripts
union all select 'users', count(*) from users
union all select 'folders', count(*) from folders
union all select 'folder_shares', count(*) from folder_shares;

.print '-- bản ghi mồ côi (kỳ vọng: 0)'
select 'orphan_transcripts' as muc, count(*) as so_luong
from transcripts t left join meetings m on m.id = t.meeting_id where m.id is null
union all
select 'orphan_files', count(*)
from files f left join meetings m on m.id = f.meeting_id where m.id is null;

.print '-- nhật ký xoá/khôi phục/xoá vĩnh viễn'
select action, count(*) as so_luong from deletion_audits group by action;

.print '-- rác kiểm thử còn sót (kỳ vọng: 0)'
select count(*) as cuoc_hop_QA_con_lai from meetings where title like '%QA W%';

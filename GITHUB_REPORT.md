# Báo cáo: đưa mã nguồn E-Notebook lên GitHub (Giao việc A)

Thực hiện ngày 28–29/11/2026 trên máy chủ 192.168.200.35. Mỗi mục ghi rõ **[đã kiểm]** (có lệnh và kết quả đối chiếu) hoặc **[suy đoán]**.

## 1. Kết quả chính

| Mục | Giá trị |
|---|---|
| Kho GitHub | https://github.com/QuanBuiNguyen/enotebook-thesis |
| Chế độ | **private** [đã kiểm: `gh api repos/QuanBuiNguyen/enotebook-thesis` → `"private": true`] |
| Tag | `thesis-20261130` (annotated, object `116e3faa22b76b327012e0c199e7fd5d848fddf5`) |
| Commit của tag | **`06179e6f114470b112ef260c5313a2c5d29647f3`** [đã kiểm trên GitHub qua API `git/tags`] |
| Nhánh | `main`. Commit báo cáo này nằm sau tag; mã nguồn không đổi |
| Git-dir trên máy chủ | `/mnt/usb/huong/enotebook-thesis.git`, work-tree = `/mnt/usb/huong/cohere_streaming_web` |
| Tác giả commit | `BNQuan <bui.nguyen.quan94@gmail.com>`, theo xác nhận của học viên |

**Cách làm.** Học viên chọn phương án "kho mới, ảnh chụp sạch". Nguyên nhân: lịch sử repo gốc chứa bí mật (mục 4). Kho mới có git-dir riêng nhưng trỏ vào đúng thư mục đang chạy. Vì thế cây trong tag chính là cây đang chạy, không qua bản sao. Repo gốc (`master` @ `ffefd64`) và lịch sử của nó **không bị sửa**: không commit, không rewrite, không push. Mọi thao tác git chạy bằng user `huong` (`sudo -u huong`), nên object không bị đổi sang chủ sở hữu root. Sau khi push, toàn bộ git-dir đã được `chown huong:huong` lại [đã kiểm: `find ! -user huong` → 0].

Thực nghiệm (Giao việc B) nên ghi mã commit `06179e6`. Có thể đặt `ENOTEBOOK_APP_VERSION=thesis-20261130` khi triển khai lại, để `/health` trả đúng nhãn.

## 2. Các commit đã tạo

| Commit | Nội dung | Số tệp |
|---|---|---|
| `e9d6254` | Thêm .gitignore cho kho luận văn | 1 |
| `a038939` | Backend Go: API, WebSocket, lưu trữ SQLite và dịch vụ nghiệp vụ | 126 |
| `dd0d39f` | Dịch vụ ASR Python: máy chủ FastAPI và lõi phiên âm streaming | 41 |
| `eef03b5` | Frontend: giao diện web HTMX/Alpine, PWA, phông chữ và logo | 41 |
| `8e37a31` | Triển khai: Docker Compose, nginx, Kubernetes, giám sát và script vận hành | 32 |
| `0d99991` | Kiểm thử và đánh giá: pytest, kiểm thử Go, script đo WER/CER và benchmark | 181 |
| `06179e6` | Tài liệu: README kiến trúc, tài liệu thiết kế, nghiên cứu và bản Markdown luận văn ← **tag** | 78 |

Tổng 500 tệp, 5,8 MB [đã kiểm: GitHub tree API trả 500 blob].

**Tệp đã sửa trong cây đang chạy.** Không tệp nào được dịch vụ đọc lúc chạy hay lúc build; `.dockerignore` đã loại `README.md` và `.gitignore`.
- `.gitignore`: thêm luật loại trừ (mục 3); sửa luật `vendor/` để giữ phông chữ và logo.
- `README.md`: viết lại theo yêu cầu (kiến trúc, ba đường xử lý, thư mục, Docker Compose, mô hình, giấy phép). README cũ vẫn còn trong lịch sử repo gốc.
- `.env.example`: bổ sung 9 biến đang dùng mà bản mẫu còn thiếu, giá trị bí mật để trống. Docker Compose chỉ đọc `.env`, không đọc tệp này.

Tác vụ này không chạy lệnh restart, rebuild hay dừng container nào. Các lệnh Docker đã dùng: `docker exec` (sha256sum, find), `docker cp` (sao binary ra để đọc build info), `docker ps`, `docker inspect`, và `docker run --rm golang:1.26-alpine` (container tạm để build/test bản clone).

**Lưu ý: máy chủ đã khởi động lại lúc 20:05–20:06 ngày 28/11/2026, trong khi tác vụ đang chạy** [đã kiểm: `journalctl --list-boots`, `uptime -s`]. Boot trước kết thúc đột ngột, không có chuỗi log tắt máy bình thường. Ngay trước đó (20:04) có bàn phím USB được cắm vào máy và mạng `eno2` mất kết nối. Có thể đây là khởi động lại cứng tại máy [suy đoán], không phải do lệnh của tác vụ này. 6 container E-Notebook là đúng các container cũ: ngày tạo không đổi, image không đổi, `restart: unless-stopped` tự chạy lại lúc 20:06. Đối chiếu ở mục 5 làm trước lúc khởi động lại. Vì container và image không đổi nên kết quả vẫn đúng. Nên báo việc khởi động lại cho người quản trị máy chủ, vì `enotebook-llm`/vLLM dùng chung GPU cũng bị ảnh hưởng.

## 3. Tệp bị loại và lý do

| Tệp / nhóm | Lý do |
|---|---|
| `.env`, `.env.bak-confirm-dialog`, `.env.bak-nemotron-20261003-001422`, `.env.bak-xoatoken-20261001-105220` | Chứa token HuggingFace, JWT secret, khóa API |
| `backend/login.json` | Tên đăng nhập và mật khẩu |
| `ssl/server.key`, `ssl/server.crt`, `certs/` | Khóa riêng TLS và chứng chỉ |
| `.hf-cache/` (~12 GB), `models/gipformer-65m/*.onnx` (~73 MB) | Trọng số mô hình; tải lại theo README |
| `logs/` (gồm `logs/smoke_20s.wav`) | Log và âm thanh |
| `data/`, `*.db`, `*.sqlite` | Cơ sở dữ liệu (dữ liệu chạy nằm trong Docker volume, không ở cây mã) |
| `backend/server` (8,5 MB) | Binary Go đã build |
| `backend/public/node_modules`, `vendor/js`, `vendor/css`, `vendor/webfonts`, `vendor/fonts/files/`, `vendor/fonts/jetbrains-mono.css` | Thư viện frontend, do `backend/Dockerfile` tải bằng npm lúc build |
| `docs/thesis/E-Notebook-tong-hop.docx`, `docs/thesis/thesis-reference.docx` | Tệp Word nhị phân; học viên chọn chỉ giữ bản `.md` |
| `*.bak*` (5 tệp `docker-compose*.bak-*`, `main.go.bak-*`, `*.py.bak-*`), `deploy/nginx/enotebook-https.conf.new` | Bản sao lưu hoặc nháp cục bộ, không phải mã đang chạy |
| `opencode.jsonc` | Cấu hình công cụ AI cá nhân |
| `docs/.archive/` (27 tệp kế hoạch cũ) | `.gitignore` gốc đã loại `.archive/` từ trước |
| `backend/public/btl86.png` | Đã bị xóa trong cây làm việc |

Các luật trên đã có trong `.gitignore`, nên clone kho mới không thể vô tình thêm lại các tệp này.

## 4. Quét bí mật

Máy chủ không có gitleaks, trufflehog hay detect-secrets. Đã dùng `git log -p -G`, `git grep` và `grep -r` với các mẫu:
- Mẫu mạnh: `hf_…`, `sk-…`, `BEGIN … PRIVATE KEY`, `AKIA…`, `ghp_/gho_…`, `AIza…`, `xox[bap]-…`, JWT `eyJ….eyJ….`
- Mẫu yếu: gán `password|secret|token|api_key = <chuỗi>`.
- Đối chiếu từng giá trị bí mật thật trong `.env` (`HF_TOKEN`, `JWT_SECRET`, `ADMIN_TOKEN`, `AI_API_KEY`, `PUBLIC_STT_LLM_KEY`) với nội dung kho mới.
- Rà tên tệp nhạy cảm trong toàn bộ object của repo gốc (`rev-list --objects --all`, gồm cả 5 stash).

### 4.1 Lịch sử repo gốc: CÓ bí mật [đã kiểm]

| Bí mật | Commit | Còn ở HEAD gốc `ffefd64`? |
|---|---|---|
| Khóa riêng RSA `ssl/server.key` | `1353e0b` | **Có** |
| `backend/login.json` (`username`/`password`) | `4560a51` | **Có** |
| Token HuggingFace `hf_nWl…` và `hf_QxU…` trong `README.md`, `docs/PLAN.md` | `1353e0b`, `7a1f6a3`, `f4e1bb1` | Không |
| `backend/enotebook.db` (SQLite) | 9 commit, gỡ ở `f711ff0` | Không |
| 30 tệp `my_dataset/*.wav` kèm transcript, `backend/server.exe`, `cmd.exe`, `.docx` | nhiều commit | Không |

Token HF đang dùng (`hf_RZy…`) **không** nằm trong lịch sử.

**Xử lý:** lịch sử gốc không được đẩy. Kho mới chỉ có 7 commit tạo từ cây hiện tại.

**Kho cũ.** Remote cũ là `git@github.com:ASR-v-v-n/cohere_streaming_web.git`, với `origin/master` = `ffefd64`, tức đã chứa các bí mật trên. Ngày 29/11, API GitHub trả **404** cho cả tài khoản QuanBuiNguyen lẫn truy cập ẩn danh. Như vậy kho này **không public**. Nó có thể là private hoặc đã bị xóa; chưa xác định được [suy đoán].

**Việc học viên nên làm:**
1. Thu hồi 2 token `hf_nWl…` và `hf_QxU…` trên HuggingFace.
2. Coi khóa trong `ssl/server.key` là đã lộ và không dùng lại. nginx hiện dùng `certs/enotebook.key`. Đây là cặp khóa khác: public key có SHA-256 bắt đầu `42e3f482…`, còn `ssl/server.key` là `7d2f7057…` [đã kiểm bằng `openssl pkey -pubout`]. Vì vậy TLS đang chạy không bị ảnh hưởng.
3. Đổi mật khẩu ghi trong `login.json` nếu tài khoản đó còn dùng.
4. Nếu kho `ASR-v-v-n` còn tồn tại: để private hoặc xóa.

### 4.2 Kho mới: SẠCH [đã kiểm]

- Mẫu mạnh: chỉ có `sk-bi-mat-that-su-1234567890` trong `backend/internal/services/secret_box_test.go`. Đây là giá trị giả dùng làm dữ liệu kiểm thử.
- Không giá trị bí mật nào của `.env` xuất hiện trong kho, trừ `ADMIN_TOKEN` (xem dưới).
- Không có tệp `.env`, `.key`, `.pem`, `.db`, `.wav`, `.onnx` hay `login.json` [đã kiểm trên cây GitHub].
- Mật khẩu thử nghiệm `admin` / `w01-Pass!23` nằm trong `scripts/w01_e2e_local.py`. Script này chạy E2E với tài khoản tự tạo trên máy cục bộ.

**Điểm yếu cấu hình (không phải lộ bí mật).** `ADMIN_TOKEN` trong `.env` đang chạy trùng đúng chuỗi mẫu trong `.env.example` và `docs/thesis/05-trien-khai-hieu-nang.md`. Tức là token quản trị dịch vụ ASR là chuỗi ai cũng biết. Cổng ASR chỉ bind `127.0.0.1:2001`, nên chỉ truy cập được từ máy chủ [đã kiểm trong `docker-compose.yml`]. Đổi token cần restart `cohere-asr-v2`, nên chưa làm. Đề nghị đổi sau khi xong thực nghiệm.

Ngoài ra, `docker-compose.yml` truyền `HF_TOKEN` làm build arg, nên token có thể bị ghi vào lịch sử layer của image `cohere-asr:v2.0.0` [suy đoán, chưa kiểm `docker history`]. Không đẩy image này lên registry công khai.

## 5. Đối chiếu kho với hệ thống đang chạy

- **ASR** [đã kiểm]: 35/35 tệp `.py` trong `cohere_asr/`, `server/`, `utils/` của container `cohere-asr-v2` trùng sha256 với cây đã commit.
- **Backend static** [đã kiểm]: 19/19 tệp trong `/app/public` của `enotebook-backend` (ngoài `vendor/`) trùng sha256.
- **Backend Go** [kiểm một phần]:
  - Danh sách phụ thuộc và phiên bản trong binary (`go version -m`) khớp đúng `backend/go.mod`.
  - Không có tệp `.go` nào sửa sau thời điểm tạo container (15/11/2026 21:17).
  - Chưa chứng minh được binary build từ đúng mã này (build không tái lập vì thiếu `-trimpath`).
- `/health` của backend trả `version: 1baccd6-ime-guard`. Nhãn này lấy từ `ENOTEBOOK_APP_VERSION` trong `.env`, không phải một commit git có thật.
- **Clone sạch build được** [đã kiểm]: `go build` và `go vet ./...` rc=0 trong `golang:1.26-alpine`; `python3 -m compileall` không lỗi.

## 6. Kiểm thử (chạy trên clone sạch)

`go test ./...` [đã kiểm]:
- PASS: `database`, `logging`, `models`, `services`.
- FAIL: 6 test, đều là lỗi có sẵn trong cây đang chạy, không do việc đóng gói:
  - 5 test trong `internal/benchmark` (`TestCompareRuns_*`, `TestValidateLabelSet_SeedFixtureIsClean`, `TestAssessLabelSetReadiness_*`) cần `scripts/bench/seed-labels.json`. Tệp này không tồn tại ở đâu trên máy chủ.
  - `TestMeetingDetailRendersNotesAndExecutableMeetingID` (`internal/handlers`) báo `detail contains fmt error artifacts; handler arguments do not match the template`.

`pytest`: **chưa chạy**. Kiểm thử Python cần torch và mô hình, có thể tranh GPU với vLLM đang chạy.

## 7. Số dòng mã (`git ls-files … | xargs cat | wc -l`, tại tag) [đã kiểm]

| Nhóm | Tệp | Dòng |
|---|---:|---:|
| Go (không gồm test) | 112 | 30 437 |
| Go test (`*_test.go`) | 110 | 17 760 |
| Python, dịch vụ ASR (`cohere_asr/`, `server/`, `utils/`) | 35 | 13 117 |
| Python, kiểm thử (`tests/`) | 53 | 10 213 |
| Python, script đánh giá/vận hành (`scripts/`) | 22 | 4 057 |
| JavaScript | 7 | 3 419 |
| CSS | 5 | 5 801 |
| HTML ứng dụng (gồm template Go) | 11 | 3 055 |
| Shell / PowerShell / Batch | 14 | 856 |
| YAML / Dockerfile / nginx | 9 | 829 |
| Tài liệu Markdown + HTML (`docs/`, README) | 80 | 16 994 |

Số liệu là dòng vật lý, gồm cả dòng trống và chú thích; máy chủ không có `cloc`. Không tính tệp nhị phân (ảnh, phông chữ).

## 8. Quyền sở hữu mã

- Commit cũ đứng tên RunamiYachiyo, greatsaiyanman98 và phudu. Cả ba dùng chung email `greatsaiyanman98@gmail.com` hoặc noreply của RunamiYachiyo.
- Remote cũ thuộc tổ chức `ASR-v-v-n`.
- Học viên xác nhận toàn bộ mã là của mình và không có mã của người khác hay của đơn vị công tác. Đây là xác nhận của học viên, không phải kết quả kiểm tra kỹ thuật.
- Không tìm thấy mã bên thứ ba chép vào kho: không có header copyright hay license lạ [đã kiểm bằng grep]. Phông chữ trong kho (Be Vietnam Pro, Inter, Lora) dùng SIL OFL-1.1, cho phép phân phối lại [suy đoán theo công bố của dự án phông].

## 9. Chưa làm được hoặc còn mở

1. Chưa thu hồi bí mật trong lịch sử cũ (mục 4.1). Việc này cần học viên làm trên HuggingFace và GitHub.
2. Chưa xác định kho `ASR-v-v-n/cohere_streaming_web` đang private hay đã bị xóa.
3. Giấy phép mô hình: chỉ kiểm được 2/11 từ model card trong cache (`welcomyou/vibert-capu-onnx`: CC-BY-SA-4.0; `facebook/wav2vec2-base-960h`: Apache-2.0). README ghi rõ các mô hình còn lại "chưa kiểm". Lưu ý NLLB-200 theo công bố là CC-BY-NC-4.0 (phi thương mại).
4. Giấy phép thư viện trong README lấy theo hiểu biết chung, chưa đối chiếu tệp LICENSE.
5. Chưa chạy `pytest` (mục 6). Chưa sửa 6 test Go đang hỏng; việc sửa nằm ngoài phạm vi giao việc.
6. `ADMIN_TOKEN` đang chạy là chuỗi mẫu (mục 4.2); chưa đổi vì cần restart.
7. Thông tin đăng nhập `gh` của tài khoản QuanBuiNguyen được lưu dạng văn bản thuần tại `/root/snap/gh/640/.config/gh/hosts.yml`. Nếu không muốn giữ trên máy chủ dùng chung: `gh auth logout -h github.com -u QuanBuiNguyen`.
8. Repo gốc vẫn còn 75 tệp sửa và 192 tệp chưa theo dõi so với `ffefd64`. Đây là chủ đích: repo gốc không bị đụng tới. Thay đổi mới về sau phải commit vào kho mới bằng lệnh:
   `sudo -u huong git --git-dir=/mnt/usb/huong/enotebook-thesis.git <lệnh>`
   (git-dir đã đặt `core.worktree`, nên chạy ở thư mục nào cũng được).

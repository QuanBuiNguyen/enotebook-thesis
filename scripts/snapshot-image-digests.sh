#!/usr/bin/env bash
# F-W00-07 — ghim "mã ảnh" (image ID + digest) của các dịch vụ đang chạy vào tài liệu.
#
# Vì sao: docker-compose dùng thẻ (tag) thay đổi được (cohere-asr:v2.0.0 …) nên "đang chạy
# bản nào" không suy ra được từ docker-compose.yml. Thẻ mutable là CHỦ Ý (quy trình deploy
# phải build lại cùng thẻ), nên bù bằng cách ghi mã ảnh thật vào tài liệu mỗi lần phát hành.
#
# Dùng: chạy TRÊN MÁY CHỦ rồi lưu kết quả thành docs/image-digests-<ngày>.md
#   bash scripts/snapshot-image-digests.sh > /tmp/digests.md   (rồi scp về máy trạm)
set -u
echo "# Mã ảnh các dịch vụ đang chạy — $(date '+%Y-%m-%d %H:%M %Z')"
echo
echo "| Dịch vụ | Thẻ (như trong compose) | Mã ảnh (12 ký tự đầu) | Digest |"
echo "|---|---|---|---|"
for c in cohere-asr-v2 enotebook-backend enotebook-https enotebook-chroma enotebook-llm enotebook-translation; do
    if ! docker inspect "$c" >/dev/null 2>&1; then
        echo "| \`$c\` | — | (không chạy) | — |"
        continue
    fi
    img=$(docker inspect -f '{{.Config.Image}}' "$c")
    id=$(docker inspect -f '{{.Image}}' "$c" | cut -c1-19 | sed 's/^sha256://')
    dig=$(docker image inspect "$img" --format '{{join .RepoDigests "\n"}}' 2>/dev/null | head -1)
    [ -z "$dig" ] && dig="(ảnh cục bộ, chưa đẩy lên kho)"
    echo "| \`$c\` | $img | \`${id:0:12}\` | \`$dig\` |"
done

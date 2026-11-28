import io, os, sys

repo = "/mnt/usb/huong/cohere_streaming_web"
compose = os.path.join(repo, "docker-compose.yml")
envfile = os.path.join(repo, ".env")
host_key_path = "/mnt/usb/huong/enotebook-deploy/secrets/enote_secret_key"

with io.open(compose, encoding="utf-8") as fh:
    s = fh.read()

if "ENOTE_SECRET_KEY_FILE" in s:
    print("docker-compose.yml: da co cau hinh khoa, bo qua")
else:
    anchor_env = "      - TRANSLATION_SERVICE_URL=${TRANSLATION_SERVICE_URL:-http://translation:2002}\n"
    anchor_vol = "      - backend-uploads:/app/uploads\n"
    assert anchor_env in s, "khong tim thay dong moi truong cua backend"
    assert anchor_vol in s, "khong tim thay dong volume cua backend"
    s = s.replace(anchor_env, anchor_env + "      - ENOTE_SECRET_KEY_FILE=/run/secrets/enote_secret_key\n", 1)
    s = s.replace(anchor_vol, anchor_vol + "      - ${ENOTE_SECRET_FILE_HOST:-/dev/null}:/run/secrets/enote_secret_key:ro\n", 1)
    with io.open(compose, "w", encoding="utf-8") as fh:
        fh.write(s)
    print("docker-compose.yml: da them bien moi truong + mount file khoa (chi doc)")

if os.path.exists(envfile):
    with io.open(envfile, encoding="utf-8") as fh:
        e = fh.read()
else:
    e = ""
if "ENOTE_SECRET_FILE_HOST" not in e:
    if e and not e.endswith("\n"):
        e += "\n"
    e += "\n# W05: vi tri file khoa ma hoa bi mat (quyen 600) tren may chu\nENOTE_SECRET_FILE_HOST=%s\n" % host_key_path
    with io.open(envfile, "w", encoding="utf-8") as fh:
        fh.write(e)
    print(".env: da them ENOTE_SECRET_FILE_HOST")

if not os.path.exists(host_key_path):
    print("THIEU FILE KHOA: %s" % host_key_path)
    sys.exit(1)
print("file khoa: %s (%d byte, quyen %o)" % (host_key_path, os.path.getsize(host_key_path), os.stat(host_key_path).st_mode & 0o777))
print("OK")

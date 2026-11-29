"""Chạy các hàm test_* của một tệp kiểm thử (image ASR không có pytest). In PASS/FAIL và tổng."""
import importlib.util
import sys
import traceback

ok = n = 0
for path in sys.argv[1:]:
    spec = importlib.util.spec_from_file_location(path.rsplit("/", 1)[-1][:-3], path)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    for name in sorted(x for x in dir(m) if x.startswith("test_")):
        n += 1
        try:
            getattr(m, name)()
            ok += 1
            print("PASS", m.__name__, name)
        except Exception:
            print("FAIL", m.__name__, name)
            traceback.print_exc()
print(f"{ok}/{n} đạt")

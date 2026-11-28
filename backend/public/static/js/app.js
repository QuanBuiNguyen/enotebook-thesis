// ── Auth helpers ──────────────────────────────────────────────
const TOKEN_KEY = 'enote_token';
const THEME_KEY = 'enote_theme';


// Alpine shell owns drawer state; desktop collapse stays independent of mobile.
function enoteShell() {
    return {
        sidebarOpen: true,
        mobile: window.matchMedia('(max-width: 767px)').matches,
        mobileOpen: false,
        activeTab: 'dashboard',
        tabNames: { dashboard: 'Tổng quan', users: 'Người dùng', orgs: 'Đơn vị', asr: 'Thiết lập ASR', ai: 'Kết nối AI', utilities: 'Dịch thuật', settings: 'Cài đặt', trash: 'Thùng rác', voiceprints: 'Giọng mẫu', meetings: 'Cuộc họp' },
        syncViewport() {
            const next = window.matchMedia('(max-width: 767px)').matches;
            if (next !== this.mobile) this.closeMenu(false);
            this.mobile = next;
        },
        toggleMenu() {
            if (!this.mobile) { this.sidebarOpen = !this.sidebarOpen; return; }
            if (this.mobileOpen) { this.closeMenu(); return; }
            this.mobileOpen = true;
            this.$nextTick(() => this.$refs.side.querySelector('button').focus());
        },
        closeMenu(restoreFocus = true) {
            if (!this.mobileOpen) return;
            this.mobileOpen = false;
            if (restoreFocus) this.$nextTick(() => this.$refs.menuToggle.focus());
        },
        trapMenuFocus(event) {
            if (!this.mobile || !this.mobileOpen) return;
            const items = [...this.$refs.side.querySelectorAll('a, button')].filter(el => !el.disabled && el.getClientRects().length);
            const first = items[0], last = items[items.length - 1];
            if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus(); }
            else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
        }
    };
}

function getToken() { return localStorage.getItem(TOKEN_KEY); }
function setToken(t) { localStorage.setItem(TOKEN_KEY, t); }
function clearToken() { localStorage.removeItem(TOKEN_KEY); }
function handleUnauthorized() {
    clearToken();
    localStorage.removeItem('enote_user');
    const overlay = document.getElementById('login-overlay');
    const app = document.getElementById('app-shell');
    if (overlay) overlay.style.display = 'flex';
    if (app) app.style.display = 'none';
}
async function fetchWithAuth(url, options) {
    const token = getToken();
    const headers = (options && options.headers) || {};
    if (token) headers['Authorization'] = 'Bearer ' + token;
    const res = await fetch(url, { ...options, headers });
    if (res.status === 401) handleUnauthorized();
    return res;
}
function decodeToken(token) {
    try {
        const base64Url = token.split('.')[1];
        const base64 = base64Url.replace(/-/g, '+').replace(/_/g, '/');
        return JSON.parse(atob(base64));
    } catch { return {}; }
}
function currentRole() { return decodeToken(getToken()).role || ''; }
function isAdmin() { return currentRole() === 'admin'; }
function preferredThemeMode() { return localStorage.getItem(THEME_KEY) || 'light'; }
function resolvedTheme(mode) {
    if (mode === 'dark' || mode === 'light') return mode;
    return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}
function applyTheme(mode) {
    const actual = resolvedTheme(mode);
    document.documentElement.style.colorScheme = actual;
    document.body.classList.toggle('theme-dark', actual === 'dark');
    document.body.classList.toggle('theme-light', actual === 'light');
    document.body.dataset.themeMode = mode;
    document.querySelectorAll('button[data-theme-mode]').forEach(btn => {
        btn.classList.toggle('active', btn.dataset.themeMode === mode);
        btn.setAttribute('aria-pressed', String(btn.dataset.themeMode === mode));
    });
    const css = getComputedStyle(document.body);
    for (const chart of [window._activityChart, window._resourceChart]) {
        if (!chart || !chart.canvas || !chart.canvas.isConnected) continue;
        for (const scale of Object.values(chart.options.scales)) {
            scale.ticks.color = css.getPropertyValue('--text-dim').trim();
            scale.grid.color = css.getPropertyValue('--border').trim();
        }
        if (chart === window._activityChart) {
            chart.data.datasets[0].borderColor = css.getPropertyValue('--primary').trim();
            chart.data.datasets[0].backgroundColor = css.getPropertyValue('--primary-subtle').trim();
        }
        chart.update('none');
    }
}
function setTheme(mode) {
    localStorage.setItem(THEME_KEY, mode);
    applyTheme(mode);
}

// Inject JWT into every HTMX request
document.addEventListener('htmx:configRequest', (e) => {
    const token = getToken();
    if (token) e.detail.headers['Authorization'] = 'Bearer ' + token;
});
// hx-confirm → modal của app thay window.confirm() native (dialog "says")
document.addEventListener('htmx:confirm', (e) => {
    if (!e.detail.question || (e.detail.elt && e.detail.elt.hasAttribute('data-native-confirm'))) return;
    e.preventDefault();
    confirmDialog(e.detail.question, { confirmText: 'Xác nhận' }).then(ok => {
        // issueRequest(true) phát lại request gốc, bỏ qua bước confirm
        if (ok) e.detail.issueRequest(true);
    });
});
document.addEventListener('htmx:beforeRequest', (e) => {
    const path = e.detail.pathInfo && e.detail.pathInfo.requestPath;
    if (path && path.startsWith('/api/') && path !== '/api/login' && !getToken()) {
        e.preventDefault();
    }
});
document.addEventListener('htmx:afterRequest', (e) => {
    if (e.detail.xhr && e.detail.xhr.status === 401) {
        handleUnauthorized();
    }
});

function showToast(message, type = 'info') {
    const area = document.getElementById('toast-area');
    if (!area) return;
    // Giới hạn stack: bỏ toast cũ nhất khi vượt 4
    while (area.children.length >= 4) area.firstElementChild.remove();
    const icon = type === 'success' ? 'fa-circle-check' : type === 'error' ? 'fa-triangle-exclamation' : 'fa-circle-info';
    const node = document.createElement('div');
    node.className = `toast toast-${type === 'warning' ? 'info' : (type || 'info')}`;
    node.setAttribute('role', 'status');
    node.innerHTML = `<i aria-hidden=\"true\" class="fas ${icon}"></i><span>${message}</span>`;
    const dismiss = () => {
        if (!node.isConnected) return;
        node.classList.add('is-leaving');
        setTimeout(() => node.remove(), 180);
    };
    node.addEventListener('click', dismiss);
    setTimeout(dismiss, 3200);
    area.appendChild(node);
}

// ── Chặn phím của bộ gõ (IME) ──────────────────────────────────────────────
// Khi đang ghép dấu (Telex/VNI tiếng Việt, hay CJK), trình duyệt bắn keydown để
// CHỐT composition TRƯỚC compositionend ⇒ handler thường thấy Enter/Escape và chạy
// hành động giữa lúc người dùng còn đang gõ. Cần CẢ hai tín hiệu: `isComposing`
// là chuẩn, `keyCode === 229` là fallback cho IME/WebKit cũ chỉ báo 229.
// Đừng bỏ nhánh 229 nếu chưa đo lại trên ma trận trình duyệt.
const IME_PROCESSING_KEY_CODE = 229;
function isImeKeyEvent(e) {
    return e.isComposing === true || e.keyCode === IME_PROCESSING_KEY_CODE;
}

// Confirm dialog — dùng <dialog> native: top layer, chặn focus ra ngoài, Esc, ::backdrop
// do trình duyệt lo. Luật (Modern Web Guidance, guide "dialog"): KHÔNG thêm role="dialog",
// aria-modal, focus trap hay handler Esc tự viết; nút an toàn (Hủy) nhận focus đầu tiên.
let confirmDlg = null;
function confirmDialog(message, opts) {
    const options = opts || {};
    if (!confirmDlg) {
        confirmDlg = document.createElement('dialog');
        confirmDlg.id = 'confirm-dialog';
        confirmDlg.className = 'modal-dialog';
        confirmDlg.setAttribute('closedby', 'any');           // progressive enhancement: click ra ngoài = đóng
        confirmDlg.setAttribute('aria-labelledby', 'confirm-dialog-title');
        confirmDlg.innerHTML = `
            <h2 class="modal-dialog-title" id="confirm-dialog-title">Xác nhận</h2>
            <p class="fw-600 m-0" data-confirm-message></p>
            <div class="flex gap-2 justify-end">
                <button type="button" class="btn btn-ghost btn-sm" data-confirm-cancel>Hủy</button>
                <button type="button" class="btn btn-danger btn-sm" data-confirm-ok></button>
            </div>`;
        document.body.appendChild(confirmDlg);
        // closedby="any" đã lo light dismiss ở trình duyệt mới; listener chỉ là fallback
        // cho bản chưa hỗ trợ (kiểm bằng chính prototype, đừng đoán theo phiên bản).
        if (!('closedBy' in HTMLDialogElement.prototype)) {
            confirmDlg.addEventListener('click', (e) => { if (e.target === confirmDlg) confirmDlg.close('cancel'); });
        }
    }
    const msgEl = confirmDlg.querySelector('[data-confirm-message]');
    const okBtn = confirmDlg.querySelector('[data-confirm-ok]');
    const cancelBtn = confirmDlg.querySelector('[data-confirm-cancel]');
    msgEl.textContent = message;
    okBtn.textContent = options.confirmText || 'Xác nhận';
    cancelBtn.onclick = () => confirmDlg.close('cancel');
    okBtn.onclick = () => confirmDlg.close('confirm');
    return new Promise((resolve) => {
        const onClose = () => {
            confirmDlg.removeEventListener('close', onClose);
            const ok = confirmDlg.returnValue === 'confirm';
            confirmDlg.returnValue = '';   // tránh giá trị cũ rò sang lần mở sau
            resolve(ok);
        };
        confirmDlg.addEventListener('close', onClose);
        confirmDlg.showModal();
        cancelBtn.focus();                 // hành động an toàn, không phải nút xoá
    });
}



// ════════════════════════════════════════════════════════════════════════════
// W09 — URL UI xem được: deep link, reload, Back/Forward, bộ lọc nhất quán
//
// Vấn đề cũ (UX-01/02): mọi mục trong thanh bên là `href="#"` nên URL luôn là `/`;
// reload và Back/Forward đều quay về Tổng quan; bộ lọc nguồn và ô tìm kiếm không đi cùng
// URL nên không copy/khôi phục được; tab "Họp" được tô sáng cứng trong khi bảng lại tải
// "Tất cả" (hai quy ước class khác nhau).
//
// Ở đây: mỗi view có MỘT đường dẫn UI (máy chủ cũng phục vụ đường dẫn đó — handlers.UIPage).
// Mọi lần HTMX đổi nội dung đều được ánh xạ sang URL UI, nên các nút sẵn có (kể cả nút do
// Go sinh ra) đều có URL đúng mà không phải sửa từng template.
// ════════════════════════════════════════════════════════════════════════════

const UI_ROUTES = {
    '/dashboard': { fragment: '/api/meetings/dashboard', tab: 'dashboard' },
    '/translate': { fragment: '/api/utilities/translate', tab: 'utilities' },
    '/users': { fragment: '/api/users/management', tab: 'users' },
    '/orgs': { fragment: '/api/orgs/management', tab: 'orgs' },
    '/asr-configs': { fragment: '/api/asr-configs/page', tab: 'asr' },
    '/ai-providers': { fragment: '/api/ai-providers/page', tab: 'ai' },
    '/settings': { fragment: '/api/system/settings', tab: 'settings' },
    // Màn giọng mẫu: mảnh HTML là cả trang (handler tự trả khung nội dung).
    '/voiceprints': { fragment: '/api/speakers/page', tab: 'voiceprints' },
    '/trash': { fragment: '/trash', tab: 'trash' },
    '/meetings/new': { fragment: '/api/meetings/new', tab: 'dashboard' },
    // Trang danh sách là view RIÊNG. Trước đây dòng này trỏ về mảnh Tổng quan nên bấm
    // "Tất cả cuộc họp" lại ra Tổng quan — đo được: 0 hàng bảng, tiêu đề "Tổng quan".
    '/meetings': { fragment: '/api/meetings/page', tab: 'meetings', keepQuery: true }
};

// Mảnh HTML của API → đường dẫn UI. Cầu nối để mọi nút HTMX hiện có đều có URL.
function uiPathForFragment(fragmentPath) {
    if (!fragmentPath) return null;
    const parts = String(fragmentPath).split('?');
    const path = parts[0];
    const query = parts[1] || '';
    const withQuery = (uiPath) => (query ? uiPath + '?' + query : uiPath);

    const detail = path.match(/^\/api\/meetings\/(\d+)\/detail$/);
    if (detail) return '/meetings/' + detail[1];
    const editForm = path.match(/^\/api\/meetings\/(\d+)\/edit$/);
    if (editForm) return '/meetings/' + editForm[1] + '?form=edit';

    for (const uiPath of Object.keys(UI_ROUTES)) {
        if (path === UI_ROUTES[uiPath].fragment) return withQuery(uiPath);
    }
    if (path === '/api/meetings/table' || path === '/api/meetings/page') {
        // Chuẩn hoá lại query: bỏ tham số rỗng để URL không thành '/meetings?source='.
        return '/meetings' + filterQuery(filterState(query ? '?' + query : ''));
    }
    return null;
}

// Alpine là chủ sở hữu trạng thái tab; JS chỉ phát sự kiện, không chọc vào nội bộ Alpine.
function setActiveTab(tab) {
    window.dispatchEvent(new CustomEvent('enote-set-tab', { detail: tab }));
}

// Đường dẫn lúc khởi động (tách riêng để phần khởi động đọc được trước khi khai báo biến).
function startPathForMode() {
    return window.location.pathname;
}

function recordingActive() {
    return typeof mediaRecorder !== 'undefined' && mediaRecorder && mediaRecorder.state === 'recording';
}

function openMeeting(meetingId, options) {
    options = options || {};
    htmx.ajax('GET', '/api/meetings/' + meetingId + '/detail', { target: '#main-area' });
    if (options.push !== false) {
        history.pushState({ uiPath: '/meetings/' + meetingId }, '', '/meetings/' + meetingId);
    }
}

// Đường dẫn UI → việc cần tải. Trả false nếu không phải view đã biết.
function loadUiPath(target, options) {
    options = options || {};
    const parts = String(target).split('?');
    const path = parts[0];
    const push = options.push !== false;

    if (recordingActive()) {
        const ok = window.confirm('Đang ghi âm. Rời trang này sẽ dừng phiên ghi âm đang chạy. Tiếp tục?');
        if (!ok) return false;
    }

    const detail = path.match(/^\/meetings\/(\d+)$/);
    if (detail) {
        openMeeting(detail[1], { push: push });
        return true;
    }
    const route = UI_ROUTES[path];
    if (!route) return false;

    setActiveTab(route.tab);
    // `keepQuery`: mảnh cần đúng bộ lọc trên URL (thư mục, trạng thái). Thiếu nó thì bấm
    // thư mục mở danh sách KHÔNG lọc — im lặng sai, không báo lỗi.
    const query = route.keepQuery && parts[1] ? '?' + parts[1] : '';
    navFocusBudget = 2;
    const done = htmx.ajax('GET', route.fragment + query, { target: '#main-area' });
    if (push) history.pushState({ uiPath: target }, '', target);
    if (done && done.then) done.then(focusPageTitle);
    return true;
}

// Sau khi đổi view, tiêu điểm phải về ĐẦU trang, không rơi vào giữa nội dung.
// Đo được trước khi sửa: F5 ở /meetings rồi Tab ⇒ điểm dừng ĐẦU TIÊN là ô cuộn của bảng
// ("Danh sách biên bản"), bỏ qua toàn bộ thanh bên, đầu trang và bộ lọc — vì vùng cuộn của
// bảng có tabindex="0" (cần cho cuộn bàn phím) và HTMX đặt tiêu điểm vào nội dung vừa hoán đổi.
// Cách đúng theo mẫu SPA: đưa tiêu điểm về <h1> của view mới (tabindex="-1"), trình đọc màn
// hình đọc được tiêu đề, và nhịp Tab tiếp theo bắt đầu từ bộ lọc.
function focusPageTitle() {
    const h = document.querySelector('#main-area .page-title-text');
    if (!h) return;
    if (!h.hasAttribute('tabindex')) h.setAttribute('tabindex', '-1');
    try { h.focus({ preventScroll: true }); } catch (e) { h.focus(); }
}

// HTMX tự đặt tiêu điểm vào vùng vừa hoán đổi và gắn tabindex="-1" cho nó. Trang danh sách
// nạp mảnh bảng bằng `hx-trigger="load"` — request THỨ HAI, xong sau khi ta đã đặt tiêu điểm
// vào tiêu đề — nên nó lại kéo tiêu điểm vào #meetings-table-region (đo được: activeElement
// là div#meetings-table-region, Tab đầu tiên rơi vào ô cuộn của bảng).
// Ngân sách 2 lần: vừa đủ cho mảnh trang + mảnh bảng. Hết ngân sách thì đổi bộ lọc không
// còn kéo tiêu điểm nữa (người dùng đang gõ trong ô tìm kiếm).
let navFocusBudget = 0;
// Hàng bảng CHÈN MỚI mới có hiệu ứng vào. Giữ một tập khoá ĐÃ THẤY trong phiên: hàng nào có khoá
// chưa từng thấy mới nhận `.row-in`. KHÔNG chụp trạng thái ở `htmx:beforeSwap` — đo trên app thật
// (11/11/2026) cho thấy lúc đó #main-area đã bị thay bằng skeleton nên ảnh chụp rỗng, cả 20 hàng
// đều bị coi là mới và cùng chạy hiệu ứng. Lần dựng danh sách ĐẦU TIÊN thì không chạy (tránh nháy).
const enoteSeenRowKeys = new Set();
function enoteRowKey(tr) {
    const cell = tr.querySelector('[data-meeting-open]');
    return cell ? cell.getAttribute('data-meeting-open') : null;
}
document.addEventListener('htmx:afterSettle', (e) => {
    const target = e.detail && e.detail.target;
    if (!target || !target.querySelectorAll) return;
    const rows = Array.prototype.filter.call(target.querySelectorAll('tr'), (tr) => enoteRowKey(tr));
    if (!rows.length) return;
    const firstRender = enoteSeenRowKeys.size === 0;
    rows.forEach((tr) => {
        const key = enoteRowKey(tr);
        if (!firstRender && !enoteSeenRowKeys.has(key)) {
            tr.classList.add('row-in');
            tr.addEventListener('animationend', () => tr.classList.remove('row-in'), { once: true });
        }
        enoteSeenRowKeys.add(key);
    });
});

document.addEventListener('htmx:afterSettle', function () {
    if (navFocusBudget <= 0) return;
    navFocusBudget--;
    focusPageTitle();
});

// ── Menu hành động của hàng bảng ────────────────────────────────────────────────
// Ba nút Xem/Sửa/Xóa mỗi hàng là ba điểm dừng bàn phím một hàng. Gom vào một menu:
// mỗi hàng còn ô chọn + một nút. Menu đặt `position: fixed` (đo theo nút) để vùng cuộn
// của bảng không cắt mất; uỷ quyền trên document nên vẫn sống sau mỗi lần hoán đổi bảng.
(function () {
    let openMenu = null;

    function closeMenu(returnFocus) {
        if (!openMenu) return;
        const btn = openMenu.parentElement && openMenu.parentElement.querySelector('.act-menu-btn');
        openMenu.hidden = true;
        if (btn) {
            btn.setAttribute('aria-expanded', 'false');
            if (returnFocus) btn.focus({ preventScroll: true });
        }
        openMenu = null;
    }

    function place(list, btn) {
        const r = btn.getBoundingClientRect();
        list.hidden = false;                    // đo được kích thước sau khi hiện
        const box = list.getBoundingClientRect();
        const gap = 4;
        let top = r.bottom + gap;
        if (top + box.height > window.innerHeight - 8) top = Math.max(8, r.top - box.height - gap);
        let left = r.right - box.width;
        if (left < 8) left = 8;
        list.style.top = Math.round(top) + 'px';
        list.style.left = Math.round(left) + 'px';
    }

    document.addEventListener('click', function (e) {
        const btn = e.target.closest && e.target.closest('.act-menu-btn');
        if (btn) {
            const list = btn.parentElement.querySelector('.act-menu-list');
            const wasOpen = openMenu === list;
            closeMenu(false);
            if (wasOpen) return;
            btn.setAttribute('aria-expanded', 'true');
            place(list, btn);
            openMenu = list;
            const first = list.querySelector('button');
            if (first) first.focus({ preventScroll: true });
            return;
        }
        // Bấm ra ngoài thì đóng; bấm vào mục trong menu thì để HTMX chạy rồi đóng.
        if (openMenu) {
            if (openMenu.contains(e.target)) {
                if (e.target.closest('button')) setTimeout(function () { closeMenu(false); }, 0);
                return;
            }
            closeMenu(false);
        }
    }, true);

    document.addEventListener('keydown', function (e) {
        if (!openMenu) return;
        if (e.key === 'Escape') {
            e.preventDefault();
            closeMenu(true);
            return;
        }
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
            const items = [...openMenu.querySelectorAll('button')];
            const i = items.indexOf(document.activeElement);
            if (i < 0) return;
            e.preventDefault();
            const next = e.key === 'ArrowDown' ? (i + 1) % items.length : (i - 1 + items.length) % items.length;
            items[next].focus();
        }
    });

    window.addEventListener('resize', function () { closeMenu(false); });
    window.addEventListener('scroll', function () { closeMenu(false); }, true);

    // Bấm vào tên cuộc họp = mở biên bản (đường chuột; bàn phím có mục trong menu).
    document.addEventListener('click', function (e) {
        if (e.target.closest && e.target.closest('.act-menu')) return;
        if (e.target.closest && e.target.closest('input, a, button')) return;
        const cell = e.target.closest && e.target.closest('.td-title-open');
        if (!cell) return;
        const id = cell.getAttribute('data-meeting-open');
        if (id) openMeeting(id);
    });
})();

// ── Bố cục trang Dịch thuật: người dùng chọn một cột hay hai cột ────────────────
// Mặc định hai cột (mẫu “vào — ra”). Văn bản dài thì bấm sang một cột để mỗi ô rộng
// 1.074 px thay vì 525 px. Lựa chọn được nhớ trong localStorage.
function applyTranslateLayout(single) {
    const page = document.querySelector('.translate-page');
    if (!page) return;
    page.classList.toggle('is-single', !!single);
    const btn = document.getElementById('translate-layout-toggle');
    if (btn) {
        btn.setAttribute('aria-pressed', single ? 'true' : 'false');
        const label = btn.querySelector('.tl-label');
        if (label) label.textContent = single ? 'Hai cột' : 'Một cột';
    }
}

function toggleTranslateLayout() {
    const page = document.querySelector('.translate-page');
    if (!page) return;
    const next = !page.classList.contains('is-single');
    try { localStorage.setItem('enote_translate_single', next ? '1' : '0'); } catch (e) { /* riêng tư */ }
    applyTranslateLayout(next);
}

// Mảnh Dịch thuật được nạp lại sau mỗi lần đổi chế độ ⇒ phải áp lại lựa chọn.
document.addEventListener('htmx:afterSettle', function () {
    if (!document.querySelector('.translate-page')) return;
    let single = false;
    try { single = localStorage.getItem('enote_translate_single') === '1'; } catch (e) { single = false; }
    applyTranslateLayout(single);
});

// ── Công tắc tóm tắt tự động của một cuộc họp ──────────────────────────────────
// Quyền do MÁY CHỦ quyết (người tạo hoặc người sửa); giao diện chỉ hiện trạng thái.
// Công tắc này KHÔNG cai nút tóm tắt thủ công — tắt xong vẫn bấm tay được.
function currentMeetingId() {
    const m = location.pathname.match(/\/meetings\/(\d+)/);
    return m ? m[1] : null;
}

async function initAIAutoSwitch() {
    const bar = document.getElementById('ai-auto-bar');
    const box = document.getElementById('ai-auto-toggle');
    if (!bar || !box || box.dataset.bound === '1') return;
    const id = currentMeetingId();
    if (!id) return;
    box.dataset.bound = '1';
    try {
        const res = await fetchWithAuth('/api/meetings/' + id);
        const m = await res.json();
        box.checked = !m.ai_auto_off;
        bar.hidden = false;
        const audit = await (await fetchWithAuth('/api/meetings/' + id + '/ai-audit')).json();
        const note = document.getElementById('ai-auto-state');
        if (note && Array.isArray(audit) && audit.length) {
            const last = audit[0];
            note.textContent = 'Lần đổi gần nhất: ' + (last.enabled ? 'bật' : 'tắt') +
                ' · ' + (last.actor_name || '') + ' · job lúc đó: ' + last.job_state;
        }
    } catch (e) { /* không đọc được thì giấu thanh công tắc, không đoán trạng thái */ return; }
    box.addEventListener('change', async function () {
        const enabled = box.checked;
        box.disabled = true;
        try {
            const res = await fetchWithAuth('/api/meetings/' + id + '/ai-auto', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ enabled: enabled })
            });
            if (res.status === 403) {
                box.checked = !enabled;
                showToast('Chỉ người tạo hoặc người có quyền sửa mới đổi được công tắc này.', 'warning');
                return;
            }
            if (!res.ok) {
                box.checked = !enabled;
                showToast('Không lưu được công tắc.', 'error');
                return;
            }
            const data = await res.json();
            showToast(enabled ? 'Đã bật tóm tắt tự động.' :
                'Đã tắt tóm tắt tự động. Job đang chạy (nếu có) vẫn chạy tiếp.', 'success');
            const note = document.getElementById('ai-auto-state');
            if (note) note.textContent = 'Vừa ghi vết kiểm · job lúc đó: ' + (data.job_state || 'none');
        } catch (e) {
            box.checked = !enabled;
            showToast('Lỗi mạng: công tắc chưa được lưu.', 'error');
        } finally {
            box.disabled = false;
        }
    });
}

document.addEventListener('htmx:afterSettle', function () { initAIAutoSwitch(); });
document.addEventListener('DOMContentLoaded', function () { initAIAutoSwitch(); });

// ── Đếm lượt bấm (dụng cụ TẠM, tự tắt sau 7 ngày) ───────────────────────────────
// Chỉ những nút có `data-click-key` mới bị đếm. Máy chủ trả 410 khi hết hạn đếm; lúc đó
// đặt cờ trong localStorage để THÔI GỬI — không để lại một request lỗi mỗi lần bấm.
document.addEventListener('click', function (e) {
    const el = e.target.closest && e.target.closest('[data-click-key]');
    if (!el) return;
    if (localStorage.getItem('enote_click_log_off') === '1') return;
    fetchWithAuth('/api/ui/click', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key: el.dataset.clickKey })
    }).then(function (res) {
        if (res.status === 410) localStorage.setItem('enote_click_log_off', '1');
    }).catch(function () { /* đếm là việc phụ: lỗi mạng không được làm phiền người dùng */ });
});

// ── Giọng mẫu: nghe đúng đoạn nói của hồ sơ ─────────────────────────────────────
// Mẫu KHÔNG phải một tệp cắt sẵn: hồ sơ chỉ lưu vector, âm thanh nằm trong bản ghi gốc
// của một cuộc họp. Nên trước khi phát phải hỏi máy chủ mốc bắt đầu/kết thúc, rồi tua
// `<audio>` tới đúng mốc và tự dừng ở cuối đoạn. Hồ sơ không còn tệp gốc thì nói thẳng
// lý do — không phát một tệp khác rồi để người dùng tưởng đó là giọng của họ.
async function voiceprintPlay(profileID, btn) {
    const audio = document.getElementById('vp-audio');
    if (!audio) return;
    const label = btn ? btn.innerHTML : '';
    if (btn) { btn.disabled = true; btn.setAttribute('aria-busy', 'true'); }
    try {
        // PHẢI dùng fetchWithAuth: xác thực của app là Bearer trong localStorage, KHÔNG
        // phải cookie — fetch trần trả 401 và nút Nghe im lặng không làm gì (đo được:
        // fetch('/api/speakers/rows') trần → không có hồ sơ nào để thử).
        const res = await fetchWithAuth('/api/speakers/' + profileID + '/sample-info');
        const info = await res.json();
        if (!info.available) {
            showToast(info.reason || 'Không nghe được mẫu này.', 'warning');
            return;
        }
        audio.hidden = false;
        if (audio.dataset.profile !== String(profileID)) {
            // <audio src> không gửi được Authorization (chỉ cookie), mà app xác thực bằng
            // Bearer → tải tệp bằng fetchWithAuth rồi phát qua blob URL.
            const fileRes = await fetchWithAuth(info.url);
            if (!fileRes.ok) { showToast('Không tải được tệp ghi âm của mẫu.', 'error'); return; }
            const blob = await fileRes.blob();
            if (audio.dataset.blobUrl) URL.revokeObjectURL(audio.dataset.blobUrl);
            const url = URL.createObjectURL(blob);
            audio.dataset.blobUrl = url;
            audio.src = url;
            audio.dataset.profile = String(profileID);
        }
        const begin = () => {
            audio.currentTime = info.start;
            audio.play().catch(() => showToast('Trình duyệt chặn phát tự động.', 'warning'));
        };
        audio.onloadedmetadata = begin;
        audio.ontimeupdate = () => {
            if (audio.currentTime >= info.end) { audio.pause(); audio.ontimeupdate = null; }
        };
        if (audio.readyState >= 1) begin();
        else audio.load();
    } catch (e) {
        showToast('Không đọc được mẫu giọng.', 'error');
    } finally {
        if (btn) { btn.disabled = false; btn.removeAttribute('aria-busy'); btn.innerHTML = label; }
    }
}

// ── Tab nội dung: phát lại hiệu ứng mờ dần mỗi lần đổi tab ───────────────────────
// `animation` chỉ chạy một lần khi phần tử được dựng. Đổi tab chỉ bật/tắt `display` trên
// cùng phần tử nên lần thứ hai trở đi không có hiệu ứng (đo được: chuyển tab → 0 animation
// đang chạy, dù CSS khai `fade-in 150ms`). Cách sửa rẻ và không đụng template: gỡ animation,
// ép trình duyệt tính lại (đọc offsetWidth), rồi trả lại — animation chạy lại từ đầu.
// Vùng nội dung của màn chi tiết KHÔNG mang lớp `.tab-content` (lớp đó chỉ có trong CSS):
// các tab là `[x-show]` với lớp `.content-area` / `.transcript-layout`. Đo trên DOM thật
// rồi mới nhắm đúng — nhắm theo tên lớp trong CSS là nhắm vào chỗ không tồn tại.
const TAB_PANELS = '.meeting-workspace .content-area, .meeting-workspace .transcript-layout';

function replayTabFade() {
    document.querySelectorAll(TAB_PANELS).forEach(function (el) {
        if (el.offsetParent === null) return;      // tab đang ẩn thì bỏ qua
        el.style.animation = 'none';
        void el.offsetWidth;
        el.style.animation = '';
    });
}

document.addEventListener('click', function (e) {
    const tab = e.target.closest && e.target.closest('.tab-btn, .tab-item');
    if (!tab) return;
    requestAnimationFrame(function () { requestAnimationFrame(replayTabFade); });
});

// ── Bộ lọc: nguồn + tìm kiếm + trạng thái + trang, tất cả đi cùng URL ──
function filterState(search) {
    const params = new URLSearchParams(search === undefined ? window.location.search : search);
    return {
        source: params.get('source') || '',
        search: params.get('search') || '',
        status: params.get('status') || '',
        folder: params.get('folder') || '',
        page: params.get('page') || ''
    };
}

function filterQuery(state) {
    const params = new URLSearchParams();
    if (state.source) params.set('source', state.source);
    if (state.search) params.set('search', state.search);
    if (state.status) params.set('status', state.status);
    if (state.folder) params.set('folder', state.folder);
    if (state.page) params.set('page', state.page);
    const query = params.toString();
    return query ? '?' + query : '';
}

function syncFilterTabs(state) {
    // Một quy ước `active` cho cả hai nhóm lọc; nhóm nào đang lọc thì tab của nhóm đó sáng.
    document.querySelectorAll('#source-tabs .source-tab').forEach((tab) => {
        tab.classList.toggle('active', (tab.dataset.source || '') === (state.source || ''));
    });
    document.querySelectorAll('#status-tabs .source-tab').forEach((tab) => {
        tab.classList.toggle('active', (tab.dataset.status || '') === (state.status || ''));
    });
    const input = document.getElementById('meeting-search');
    if (input && input.value !== (state.search || '')) input.value = state.search || '';
}

function reloadMeetingTable(options) {
    options = options || {};
    const state = options.state || filterState();
    htmx.ajax('GET', '/api/meetings/table' + filterQuery(state), { target: '#meetings-table-region' });
}
window.enoteReloadMeetingTable = function() { reloadMeetingTable(); };

// ═══════════════════════════════════════════════════════════════════════════════
// Thư mục (W12 giao diện): cây thư mục trong thanh bên, lọc theo thư mục, và xếp
// cuộc họp vào thư mục.
//
// Thư mục ở đây là thư mục CỦA RIÊNG người dùng (`GET /api/folders` chỉ trả thư mục
// mình sở hữu, kèm số cuộc họp). Thư mục được người khác chia sẻ chưa có đường liệt kê
// riêng — xem phần "còn lại" của W12.
// ═══════════════════════════════════════════════════════════════════════════════

function escapeHtml_(value) {
    return String(value === undefined || value === null ? '' : value).replace(/[&<>"']/g, function (c) {
        return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
}

async function loadFolderTree() {
    const host = document.getElementById('folder-tree');
    if (!host) return;
    let folders = [];
    try {
        const response = await fetch('/api/folders', {
            headers: { 'Authorization': getToken() ? 'Bearer ' + getToken() : '' }
        });
        if (response.ok) {
            const payload = await response.json();
            const raw = Array.isArray(payload) ? payload : (payload.folders || payload.data || []);
            folders = Array.isArray(raw) ? raw : [];
        }
    } catch (error) {
        folders = [];
    }
    window.enoteFolders = folders;
    renderFolderTree();
    fillBulkFolderSelect();
    loadSharedFolders();
}

function renderFolderTree() {
    const host = document.getElementById('folder-tree');
    if (!host) return;
    // Nút chia sẻ chỉ có trên thư mục CỦA MÌNH (máy chủ cũng chặn nếu không phải chủ).
    const current = filterState().folder || '';
    const item = function (value, label, count, folderID) {
        // Mục "Tất cả cuộc họp" là nút ĐẶT LẠI bộ lọc, không phải một vị trí riêng:
        // nếu tô đậm nó khi không lọc thì thanh bên có HAI mục cùng "đang chọn"
        // (đo được: "Tổng quan" và "Tất cả cuộc họp" cùng active-link).
        const active = (value !== '' && current === value) ? ' active-link' : '';
        const query = filterQuery(Object.assign(filterState(), { folder: value, page: '' }));
        const badge = (count === undefined || count === null) ? '' :
            '<span class="folder-count">' + escapeHtml_(count) + '</span>';
        const share = folderID
            ? '<button type="button" class="folder-share-btn" title="Chia sẻ thư mục" aria-label="Chia sẻ thư mục ' +
              escapeHtml_(label) + '" hx-get="/api/folders/' + escapeHtml_(folderID) +
              '/shares/page" hx-target="#main-area"><i class="fas fa-user-group" aria-hidden="true"></i></button>'
            : '';
        return '<div class="folder-row">' +
            '<a href="/meetings' + query + '" class="folder-item' + active + '" data-ui-path="/meetings' + query + '">' +
            '<i class="fas fa-folder" aria-hidden="true"></i>' +
            '<span class="folder-name">' + escapeHtml_(label) + '</span>' + badge + '</a>' + share + '</div>';
    };

    // Không còn dòng "Tất cả cuộc họp" ở đây: nó đã thành mục điều hướng riêng (/meetings).
    // Giữ lại thì thanh bên có hai tên cho một đích — đúng lỗi đã đo ở v9.8.
    let html = '';
    const folders = window.enoteFolders || [];
    if (folders.length > 0) {
        // Chỉ hiện khi ĐÃ có thư mục: chưa có thư mục nào thì mục này trùng y "Tất cả cuộc họp"
        // và làm người dùng tưởng giao diện bị lặp.
        html += item('none', 'Chưa xếp thư mục', undefined);
        html += '<div class="folder-tree-sep" role="presentation"></div>';
        folders.forEach(function (f) {
            html += item(String(f.id), f.name, f.meeting_count, f.id);
        });
    }
    // Luôn có đường TẠO thư mục — thiếu nó thì cả tính năng thư mục không dùng được từ giao diện
    // (API đã xong từ W12 nhưng không ai tạo được thư mục đầu tiên).
    html += '<div class="folder-row"><a href="#" id="folder-new-link" class="folder-item" role="button">' +
        '<i class="fas fa-plus" aria-hidden="true"></i>' +
        '<span class="folder-name">Tạo thư mục</span></a></div>' +
        '<div class="folder-new-form hidden" id="folder-new-form">' +
        '<input id="folder-new-name" type="text" maxlength="100" placeholder="Tên thư mục mới…" aria-label="Tên thư mục mới">' +
        '<button type="button" id="folder-new-save" class="icon-btn" title="Lưu thư mục" aria-label="Lưu thư mục">' +
        '<i class="fas fa-check" aria-hidden="true"></i></button>' +
        '<button type="button" id="folder-new-cancel" class="icon-btn" title="Huỷ" aria-label="Huỷ tạo thư mục">' +
        '<i class="fas fa-xmark" aria-hidden="true"></i></button>' +
        '</div>';
    host.innerHTML = html;
    // HTMX chỉ xử lý các thuộc tính hx-* của nút vừa được chèn bằng JavaScript sau khi
    // ta gọi htmx.process(); không gọi thì nút chia sẻ trông có mà bấm không ra gì.
    if (window.htmx && typeof window.htmx.process === 'function') { window.htmx.process(host); }
}

// Thư mục người khác chia sẻ cho tôi: hiện kèm mức quyền và tên chủ thư mục.
function renderSharedFolders() {
    const host = document.getElementById('folder-shared-tree');
    const label = document.getElementById('folder-shared-label');
    if (!host) return;
    const shared = window.enoteSharedFolders || [];
    if (label) { label.classList.toggle('hidden', shared.length === 0); }
    if (shared.length === 0) { host.innerHTML = ''; return; }

    const current = filterState().folder || '';
    host.innerHTML = shared.map(function (f) {
        const active = current === String(f.id) ? ' active-link' : '';
        const query = filterQuery(Object.assign(filterState(), { folder: String(f.id), page: '' }));
        const owner = f.owner_name ? (f.owner_name + ' (' + (f.owner_username || '') + ')') : (f.owner_username || '');
        const level = f.permission === 'edit' ? 'Sửa được'
            : (f.permission === 'comment' ? 'Bình luận' : 'Chỉ xem');
        return '<a href="/dashboard' + query + '" class="folder-item' + active + '" data-ui-path="/dashboard' + query + '">' +
            '<i class="fas fa-folder-open" aria-hidden="true"></i>' +
            '<span class="folder-name">' + escapeHtml_(f.name) + '</span>' +
            '<span class="folder-permission" title="' + escapeHtml_(owner) + '">' + escapeHtml_(level) + '</span>' +
            '</a>';
    }).join('');
}

async function loadSharedFolders() {
    const host = document.getElementById('folder-shared-tree');
    if (!host) return;
    try {
        const response = await fetch('/api/folders/shared', {
            headers: { 'Authorization': getToken() ? 'Bearer ' + getToken() : '' }
        });
        if (response.ok) {
            const payload = await response.json();
            const raw = Array.isArray(payload) ? payload : (payload.folders || payload.data || []);
            window.enoteSharedFolders = Array.isArray(raw) ? raw : [];
        } else {
            window.enoteSharedFolders = [];
        }
    } catch (error) {
        window.enoteSharedFolders = [];
    }
    renderSharedFolders();
}

function fillBulkFolderSelect() {
    const select = document.getElementById('bulk-folder-select');
    if (!select) return;
    const previous = select.value;
    let html = '<option value="">— Chưa xếp thư mục —</option>';
    (window.enoteFolders || []).forEach(function (f) {
        html += '<option value="' + escapeHtml_(f.id) + '">' + escapeHtml_(f.name) + '</option>';
    });
    select.innerHTML = html;
    if (previous) select.value = previous;
}

function selectedMeetingIds() {
    return Array.from(document.querySelectorAll('.meeting-checkbox:checked'))
        .map(function (cb) { return parseInt(cb.value, 10); })
        .filter(function (n) { return !isNaN(n); });
}

// Xếp các cuộc họp đang chọn vào thư mục (hoặc bỏ khỏi thư mục khi chọn "— Chưa xếp —").
// Gọi ĐÚNG API của W12p3: PUT /api/folders/<id|none>/meetings — không thêm đường ghi
// thứ hai lệch quy tắc phạm vi.
async function enoteAssignSelectedToFolder() {
    const ids = selectedMeetingIds();
    if (ids.length === 0) {
        showToast('Chưa chọn cuộc họp nào.', 'error');
        return;
    }
    const select = document.getElementById('bulk-folder-select');
    const target = select ? (select.value || 'none') : 'none';
    const label = (select && select.value) ? select.options[select.selectedIndex].text : 'Chưa xếp thư mục';

    try {
        const response = await fetch('/api/folders/' + target + '/meetings', {
            method: 'PUT',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': getToken() ? 'Bearer ' + getToken() : ''
            },
            body: JSON.stringify({ ids: ids })
        });
        if (!response.ok) {
            const detail = await response.json().catch(function () { return {}; });
            showToast(detail.error || 'Không xếp được vào thư mục.', 'error');
            return;
        }
        const payload = await response.json().catch(function () { return {}; });
        const moved = (payload && payload.moved) ? payload.moved : ids.length;
        showToast('Đã xếp ' + moved + ' cuộc họp vào "' + label + '".', 'success');
        if (window.enoteReloadMeetingTable) { window.enoteReloadMeetingTable(); }
        loadFolderTree();
    } catch (error) {
        showToast('Không xếp được vào thư mục.', 'error');
    }
}
// KHÔNG bọc lại kiểu `window.enoteAssignSelectedToFolder = function () { return
// enoteAssignSelectedToFolder(); }`: hàm khai báo ở trên đã là biến toàn cục, dòng đó ghi đè
// chính nó và gây đệ quy vô hạn (RangeError: Maximum call stack size exceeded) — nút
// "Xếp vào thư mục" vì thế không bao giờ chạy được.
window.enoteReloadFolderTree = function () { return loadFolderTree(); };

// ── Tạo thư mục (W12 giao diện bước cuối) ─────────────────────────────────────
// Uỷ nhiệm sự kiện ở document để sống sót sau mỗi lần vẽ lại cây thư mục.
async function enoteCreateFolder() {
    const input = document.getElementById('folder-new-name');
    const name = (input && input.value ? input.value : '').trim();
    if (!name) {
        showToast('Nhập tên thư mục trước đã.', 'info');
        if (input) input.focus();
        return;
    }
    try {
        const response = await fetch('/api/folders', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': getToken() ? 'Bearer ' + getToken() : ''
            },
            body: JSON.stringify({ name: name })
        });
        if (!response.ok) {
            showToast('Không tạo được thư mục (mã ' + response.status + ').', 'error');
            return;
        }
        if (input) input.value = '';
        const form = document.getElementById('folder-new-form');
        if (form) form.classList.add('hidden');
        await loadFolderTree();
        showToast('Đã tạo thư mục “' + name + '”.', 'info');
    } catch (error) {
        showToast('Không tạo được thư mục.', 'error');
    }
}
window.enoteCreateFolder = enoteCreateFolder;

document.addEventListener('click', function (e) {
    if (!e.target || !e.target.closest) return;
    if (e.target.closest('#folder-new-link')) {
        e.preventDefault();
        const form = document.getElementById('folder-new-form');
        if (form) form.classList.remove('hidden');
        const input = document.getElementById('folder-new-name');
        if (input) input.focus();
        return;
    }
    if (e.target.closest('#folder-new-save')) {
        e.preventDefault();
        enoteCreateFolder();
        return;
    }
    if (e.target.closest('#folder-new-cancel')) {
        e.preventDefault();
        const form = document.getElementById('folder-new-form');
        if (form) form.classList.add('hidden');
        const input = document.getElementById('folder-new-name');
        if (input) input.value = '';
    }
});

document.addEventListener('keydown', function (e) {
    if (!e.target || e.target.id !== 'folder-new-name') return;
    if (isImeKeyEvent(e)) return;          // Enter để CHỐT dấu, không phải để tạo thư mục
    if (e.key === 'Enter') {
        e.preventDefault();
        enoteCreateFolder();
    } else if (e.key === 'Escape') {
        const form = document.getElementById('folder-new-form');
        if (form) form.classList.add('hidden');
    }
});

if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', loadFolderTree);
} else {
    loadFolderTree();
}


// Đổi bộ lọc: cập nhật URL trước, rồi tải lại bảng. Listener chỉ gắn MỘT lần (uỷ quyền).
function applyFilter(patch, options) {
    options = options || {};
    const state = Object.assign(filterState(), patch);
    const url = '/dashboard' + filterQuery(state);
    if (options.push !== false) history.pushState({ uiPath: url }, '', url);
    syncFilterTabs(state);
    reloadMeetingTable({ state: state });
}

document.addEventListener('DOMContentLoaded', function() {
    if (window.htmx) {
        // Không để HTMX lưu mảnh HTML vào localStorage: nội dung có thể chứa biên bản.
        htmx.config.historyCacheSize = 0;
    }

    // 1. Thanh bên: điều hướng thật + pushState.
    document.querySelectorAll('.sidebar-nav a[data-ui-path]').forEach((link) => {
        link.addEventListener('click', (event) => {
            if (event.metaKey || event.ctrlKey || event.shiftKey || event.button === 1) return;
            event.preventDefault();
            loadUiPath(link.dataset.uiPath);
        });
    });

    // 2. Nút "Tạo cuộc họp".
    const newMeetingBtn = document.getElementById('new-meeting-btn');
    if (newMeetingBtn) {
        newMeetingBtn.addEventListener('click', (event) => {
            event.preventDefault();
            loadUiPath('/meetings/new');
        });
    }

    // 3. Bộ lọc nguồn — một listener duy nhất trên vùng chứa (không nhân bản sau swap).
    const tabs = document.getElementById('source-tabs');
    if (tabs) {
        tabs.addEventListener('click', (event) => {
            const button = event.target.closest('.source-tab');
            if (!button) return;
            const source = button.dataset.source || '';
            if (window.location.pathname !== '/meetings') {
                loadUiPath('/meetings' + filterQuery(Object.assign(filterState(), { source: source, page: '' })));
                return;
            }
            applyFilter({ source: source, page: '' });
        });
    }

    // 3b. Bộ lọc trạng thái — cùng cách uỷ quyền như bộ lọc nguồn.
    const statusTabs = document.getElementById('status-tabs');
    if (statusTabs) {
        statusTabs.addEventListener('click', (event) => {
            const button = event.target.closest('.source-tab');
            if (!button) return;
            const status = button.dataset.status || '';
            if (window.location.pathname !== '/meetings') {
                loadUiPath('/meetings' + filterQuery(Object.assign(filterState(), { status: status, page: '' })));
                return;
            }
            applyFilter({ status: status, page: '' });
        });
    }

    // 3c. Phân trang: nút do máy chủ sinh và vùng chứa bị THAY MỚI sau mỗi lần hoán đổi
    // ngoài băng, nên gắn một lần trên document.body (sự kiện nổi bọt) thay vì gắn vào chính
    // phần tử — gắn vào phần tử thì mất ngay ở lần cập nhật đầu tiên, người dùng bấm không ăn.
    document.body.addEventListener('click', (event) => {
        const button = event.target.closest('#meetings-pagination [data-page]');
        if (!button) return;
        applyFilter({ page: button.dataset.page || '' });
    });

    // 4. Ô tìm kiếm: gõ tới đâu URL cập nhật tới đó, gộp cùng bộ lọc nguồn.
    const searchInput = document.getElementById('meeting-search');
    if (searchInput && !searchInput.dataset.wired) {
        searchInput.dataset.wired = '1';
        let searchTimer = null;
        searchInput.addEventListener('input', () => {
            clearTimeout(searchTimer);
            searchTimer = setTimeout(() => applyFilter({ search: searchInput.value.trim(), page: '' }), 400);
        });
    }

    // 5. Mọi lần HTMX đổi nội dung → URL UI tương ứng (nút do Go sinh ra cũng vậy).
    document.body.addEventListener('htmx:beforeRequest', (event) => {
        const info = event.detail && event.detail.pathInfo;
        const requestPath = info ? (info.requestPath || info.finalRequestPath) : null;
        // CHỈ đặt khi ánh xạ được: các mảnh nền (danh sách người nói, âm thanh…) không có URL
        // riêng, nhưng chạy xen giữa sẽ ghi đè null lên đường dẫn đang chờ và làm mất cú đẩy URL
        // (đo 01/10/2026: mở cuộc họp 218 xong URL vẫn là /dashboard).
        const mapped = uiPathForFragment(requestPath);
        if (mapped) window.enotePendingUiPath = mapped;
    });
    document.body.addEventListener('htmx:afterSettle', () => {
        if (window.enotePendingUiPath) {
            const target = window.enotePendingUiPath;
            window.enotePendingUiPath = null;
            if (window.location.pathname + window.location.search !== target) {
                history.pushState({ uiPath: target }, '', target);
            }
        }
        syncFilterTabs(filterState());
    });

    // 5b. Bộ lọc phải GHÉP với nhau: ô trạng thái, hàng nút nguồn và ô tìm kiếm nằm ở ba nơi
    // khác nhau trong DOM, mỗi nơi chỉ gửi tham số của mình ⇒ chọn cái này là mất cái kia
    // (đo 01/10/2026: chọn "Tệp" còn 9 dòng, đổi trạng thái thành 12 dòng). Trước mỗi yêu cầu
    // cho bảng, đọc trạng thái hiện tại từ giao diện và bù các tham số còn thiếu.
    if (!window.enoteSourceFilter) {
        window.enoteSourceFilter = new URLSearchParams(window.location.search).get('source') || '';
    }
    function paintSourceTabs() {
        document.querySelectorAll('[data-source]').forEach((tab) => {
            tab.classList.toggle('active', (tab.dataset.source || '') === (window.enoteSourceFilter || ''));
        });
    }
    // Phơi toàn cục: hook afterSwap ở phạm vi ngoài cần gọi được hàm này.
    window.enotePaintSourceTabs = paintSourceTabs;
    document.addEventListener('click', (event) => {
        const tab = event.target.closest('[data-source]');
        if (!tab) return;
        window.enoteSourceFilter = tab.dataset.source || '';
        paintSourceTabs();
    });
    paintSourceTabs();

    document.addEventListener('htmx:configRequest', (e) => {
        // Nhận diện theo hx-target, KHÔNG theo pathInfo: với yêu cầu do phần tử phát, trường
        // requestPath có thể RỖNG (đo 01/10/2026) khiến bộ lọc ghép âm thầm bị bỏ qua.
        const elt = e.detail.elt;
        if (!elt || !elt.getAttribute) return;
        if (!String(elt.getAttribute('hx-target') || '').includes('meetings-table-region')) return;
        const p = (e.detail.parameters = e.detail.parameters || {});
        const status = document.getElementById('meeting-status-filter');
        const search = document.querySelector('input[name="search"]');
        if (status && p.status === undefined) p.status = status.value || '';
        if (p.source === undefined) p.source = window.enoteSourceFilter || '';
        if (search && p.search === undefined) p.search = search.value || '';
    });

    // 6. Back/Forward: tải lại đúng view của URL (không dùng cache HTML của HTMX).
    window.addEventListener('popstate', () => {
        const target = window.location.pathname + window.location.search;
        const path = target.split('?')[0];
        const detail = path.match(/^\/meetings\/(\d+)$/);
        if (detail) {
            htmx.ajax('GET', '/api/meetings/' + detail[1] + '/detail', { target: '#main-area' });
            return;
        }
        if (UI_ROUTES[path]) {
            setActiveTab(UI_ROUTES[path].tab);
            const route = UI_ROUTES[path];
            const query = route.keepQuery && target.indexOf('?') >= 0 ? target.slice(target.indexOf('?')) : '';
            htmx.ajax('GET', route.fragment + query, { target: '#main-area' });
            return;
        }
        if (path === '/') {
            setActiveTab('dashboard');
            htmx.ajax('GET', '/api/meetings/dashboard', { target: '#main-area' });
        }
    });

    // 5b. Thùng rác: khôi phục / xoá vĩnh viễn. Nút do máy chủ sinh nên uỷ quyền;
    // mọi thao tác đi qua đúng hai đường API của W12 để không lệch quy tắc phạm vi.
    const mainArea = document.getElementById('main-area');
    if (mainArea) {
        mainArea.addEventListener('click', (event) => {
            const button = event.target.closest('[data-trash-action]');
            if (!button) return;
            const id = parseInt(button.dataset.meetingId, 10);
            if (!id) return;
            const action = button.dataset.trashAction;
            const reloadTrash = () => htmx.ajax('GET', '/trash', { target: '#main-area' });

            if (action === 'restore') {
                button.disabled = true;
                fetchWithAuth('/api/meetings/restore', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ ids: [id] })
                }).then((r) => {
                    if (r.ok) { showToast('Đã khôi phục cuộc họp.', 'success'); reloadTrash(); }
                    else { button.disabled = false; showToast('Không khôi phục được cuộc họp.', 'error'); }
                });
                return;
            }
            if (action === 'purge') {
                if (!window.confirm('Xoá vĩnh viễn cuộc họp này? Không khôi phục được.')) return;
                button.disabled = true;
                fetchWithAuth('/api/meetings/purge', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ ids: [id], reason: 'Xoá vĩnh viễn từ màn Thùng rác' })
                }).then((r) => {
                    if (r.ok) { showToast('Đã xoá vĩnh viễn.', 'success'); reloadTrash(); }
                    else { button.disabled = false; showToast('Không xoá vĩnh viễn được.', 'error'); }
                });
            }
        });
    }

    // 6b. URL của tab trong form "Tạo cuộc họp": /meetings/new?mode=live.
    if (startPathForMode() === '/meetings/new') {
        const mode = new URLSearchParams(window.location.search).get('mode');
        if (mode === 'upload' || mode === 'live') {
            window.dispatchEvent(new CustomEvent('enote-set-mode', { detail: mode }));
        }
    }

    // 7. Khởi động theo URL: F5 ở /ai-providers phải mở đúng "Kết nối AI".
    const startPath = window.location.pathname;
    if (startPath !== '/' && startPath !== '/index.html') {
        if (!loadUiPath(startPath + window.location.search, { push: false })) {
            history.replaceState({}, '', '/');
        } else {
            // Đánh dấu: view đã nạp theo URL. showApp() đọc cờ này để không kéo về Tổng quan.
            window.__bootViewLoaded = true;
        }
    } else {
        syncFilterTabs(filterState());
        reloadMeetingTable();
    }

    // 7b. Bấm tab trong form "Tạo cuộc họp" thì URL phải theo (để F5/copy giữ đúng tab).
    document.body.addEventListener('click', (event) => {
        const tab = event.target.closest('.tab-switch .tab-item');
        if (!tab || window.location.pathname !== '/meetings/new') return;
        const label = (tab.textContent || '').trim();
        const mode = label.includes('Ghi trực tiếp') ? 'live' : 'upload';
        if (new URLSearchParams(window.location.search).get('mode') !== mode) {
            history.replaceState({ uiPath: '/meetings/new?mode=' + mode }, '', '/meetings/new?mode=' + mode);
        }
    });

    // 8. Đang ghi âm thì cảnh báo khi rời trang (F5/đóng tab).
    window.addEventListener('beforeunload', (event) => {
        if (recordingActive()) {
            event.preventDefault();
            event.returnValue = '';
        }
    });
});

document.addEventListener('DOMContentLoaded', function() {
    const mainEl = document.querySelector('main');
    const headerEl = document.querySelector('header');
    if (mainEl && headerEl) {
        mainEl.addEventListener('scroll', function() {
            headerEl.classList.toggle('scrolled', mainEl.scrollTop > 0);
        });
    }
});

function extractError(xhr) {
    if (!xhr) return 'Thao tác thất bại';
    try {
        const json = JSON.parse(xhr.responseText || '{}');
        return json.error || json.message || xhr.statusText || 'Thao tác thất bại';
    } catch (_) {
        return xhr.responseText || xhr.statusText || 'Thao tác thất bại';
    }
}

document.addEventListener('htmx:beforeRequest', () => {
    const bar = document.getElementById('global-progress');
    if (bar) bar.classList.add('is-active');
});

document.addEventListener('htmx:afterRequest', (e) => {
    const bar = document.getElementById('global-progress');
    if (bar) bar.classList.remove('is-active');
    const method = (e.detail.requestConfig && e.detail.requestConfig.verb || '').toUpperCase();
    if (e.detail.successful && ['POST', 'PUT', 'DELETE'].includes(method)) {
        showToast('Thao tác đã hoàn tất', 'success');
    }
});

document.addEventListener('htmx:responseError', (e) => {
    showToast(extractError(e.detail.xhr), 'error');
});

// Keep actionable HTML errors visible without converting them to HTTP success.
document.addEventListener('htmx:beforeSwap', (e) => {
    const path = e.detail.xhr?.responseURL || '';
    if (/\/api\/meetings\/\d+\/summary/.test(path) && e.detail.xhr.status >= 400) {
        e.detail.shouldSwap = true;
        e.detail.isError = true;
    }
});

// ── On page load: show login if no token ──────────────────────
document.addEventListener('DOMContentLoaded', () => {
    if ('serviceWorker' in navigator && window.location.protocol !== 'file:') {
        navigator.serviceWorker.getRegistrations().then(registrations => {
            registrations.filter(r => new URL(r.scope).pathname === '/static/').forEach(r => r.unregister());
            return navigator.serviceWorker.register('/sw.js', { scope: '/' });
        }).catch(err => console.warn('Không bật được chế độ offline:', err.message));
    }
    applyTheme(preferredThemeMode());
    if (window.matchMedia) {
        window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
            if (preferredThemeMode() === 'system') applyTheme('system');
        });
    }
    const overlay = document.getElementById('login-overlay');
    const app     = document.getElementById('app-shell');
    const form    = document.getElementById('login-form');
    const errBox  = document.getElementById('login-error');
    const spinner = document.getElementById('login-spinner');
    const btn     = document.getElementById('login-btn');

    function renderUser(user) {
        const name = user.full_name || user.FullName || user.username || user.Username || 'Admin';
        const username = user.username || user.Username || '';
        const email = user.email || user.Email || '';
        const secondary = email || (username ? '@' + username : '');
        const nameEl = document.getElementById('user-name');
        const emailEl = document.getElementById('user-email');
        nameEl.textContent = name;
        nameEl.title = name;
        emailEl.textContent = secondary;
        emailEl.title = secondary;
        emailEl.style.display = secondary ? '' : 'none';
        document.getElementById('user-avatar').textContent = name.substring(0, 2).toUpperCase();
    }

    function showApp(user) {
        overlay.style.display = 'none';
        if (app) app.style.display = '';
        document.querySelectorAll('[data-role="admin"]').forEach(el => {
            el.style.display = isAdmin() ? '' : 'none';
        });
        if (user) {
            renderUser(user);
            localStorage.setItem('enote_user', JSON.stringify(user));
        } else {
            const savedUser = JSON.parse(localStorage.getItem('enote_user'));
            if (savedUser) { renderUser(savedUser); }
        }
        // hx-trigger="load" chỉ chạy một lần lúc khởi tạo trang; trước khi đăng nhập nó bị
        // htmx:beforeRequest chặn (chưa có token) nên sau khi đăng nhập phải nạp lại view.
        // Nhưng KHÔNG được luôn nạp Tổng quan: F5 ở /meetings hay /translate từng bị kéo về
        // Tổng quan (đo được trong nhật ký khởi động: 'ajax /api/meetings/page' rồi ngay
        // 'ajax /api/meetings/dashboard' + 'push /dashboard'). Bước 7 đã nạp view theo URL.
        if (!window.__bootViewLoaded) htmx.trigger('#dashboard-link', 'click');
        idbScanBackups();
    }

    function showLogin() {
        overlay.style.display = 'flex';
        if (app) app.style.display = 'none';
    }

    if (getToken()) { showApp(); } else { showLogin(); }

    form.addEventListener('submit', async (e) => {
        e.preventDefault();
        const username = document.getElementById('login-username').value.trim();
        const password = document.getElementById('login-password').value;
        if (!username || !password) return;
        btn.disabled = true;
        spinner.classList.remove('hidden');
        errBox.classList.add('hidden');
        try {
            const res = await fetch('/api/login', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ username, password })
            });
            const data = await res.json();
            if (!res.ok) throw new Error(data.error || 'Đăng nhập thất bại');
            setToken(data.token);
            showApp(data.user);
        } catch (err) {
            errBox.textContent = err.message === 'Invalid credentials' ? 'Tên đăng nhập hoặc mật khẩu chưa đúng. Vui lòng thử lại.' : err.message;
            errBox.classList.remove('hidden');
        } finally {
            btn.disabled = false;
            spinner.classList.add('hidden');
        }
    });

    const logoutBtn = document.getElementById('logout-btn');
    if (logoutBtn) {
        logoutBtn.addEventListener('click', () => {
            clearToken();
            localStorage.removeItem('enote_user');
            showLogin();
        });
    }
});

// ── Phrase chip input ──────────────────────────────────────────
function initPhraseChips(prefix) {
    const wrap = document.getElementById(prefix + '_phrase_input_wrap');
    const chipsEl = document.getElementById(prefix + '_phrase_chips');
    const input = document.getElementById(prefix + '_phrase_input');
    const hidden = document.getElementById(prefix + '_phrase_hidden');
    if (!wrap || !chipsEl || !input || !hidden) return;

    function syncHidden() {
        const texts = Array.from(chipsEl.querySelectorAll('.attendee-chip span')).map(s => s.textContent.trim());
        hidden.value = texts.join(',');
    }

    function addChip(text) {
        const t = text.trim();
        if (!t || t.length > 20) { showToast(t.length > 20 ? 'Mỗi cụm tối đa 20 ký tự' : 'Cụm trống', 'error'); return false; }
        const existing = Array.from(chipsEl.querySelectorAll('.attendee-chip span')).map(s => s.textContent.trim());
        if (existing.includes(t)) { showToast('Đã có cụm này', 'error'); return false; }
        if (existing.length >= 50) { showToast('Tối đa 50 cụm từ', 'error'); return false; }
        const chip = document.createElement('span');
        chip.className = 'attendee-chip';
        chip.style.setProperty('--chip-color', 'var(--primary)');
        chip.innerHTML = `<span>${t}</span><button type="button" class="remove-btn" onclick="removePhraseChip(this)" style="background:none;border:none;color:inherit;cursor:pointer;margin-left:0.25rem">×</button>`;
        chipsEl.appendChild(chip);
        syncHidden();
        return true;
    }

    function clearInput() { input.value = ''; }

    input.addEventListener('keydown', function(e) {
        if (isImeKeyEvent(e)) return;      // dấu phẩy/Enter của bộ gõ không được tạo chip
        if (e.key === 'Enter' || e.key === ',') {
            e.preventDefault();
            if (addChip(input.value.replace(/,/g, ''))) clearInput();
        } else if (e.key === 'Backspace' && !input.value && chipsEl.lastElementChild) {
            const last = chipsEl.lastElementChild;
            if (last.classList.contains('attendee-chip')) {
                last.remove();
                syncHidden();
            }
        }
    });

    input.addEventListener('paste', function(e) {
        const text = (e.clipboardData || window.clipboardData).getData('text');
        if (text.includes(',') || text.includes('\n')) {
            e.preventDefault();
            text.split(/[,;\n]+/).forEach(t => { if (t.trim()) addChip(t); });
            clearInput();
        }
    });

    wrap.syncHidden = syncHidden;
    wrap.addChip = addChip;
    wrap.clearInput = clearInput;
}

function removePhraseChip(btn) {
    const chip = btn.closest('.attendee-chip');
    if (chip) {
        // Save wrap reference BEFORE remove (remove() nulls parentNode → closest() returns null)
        const wrap = chip.closest('.phrase-chip-input');
        chip.remove();
        if (wrap && wrap.syncHidden) wrap.syncHidden();
    }
}

function importPhraseFile(inputEl, prefix) {
    const file = inputEl.files[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = function(e) {
        const text = e.target.result;
        text.split(/[\n,;]+/).forEach(t => { if (t.trim()) addChipByText(prefix, t); });
    };
    reader.readAsText(file);
    inputEl.value = '';
}

function addChipByText(prefix, text) {
    const wrap = document.getElementById(prefix + '_phrase_input_wrap');
    if (wrap && wrap.addChip) {
        wrap.addChip(text);
    }
}

// Fix audio source and download URLs with auth token for media elements
document.addEventListener('htmx:afterSwap', function(e) {
    var token = getToken();
    var audioChanged = false;
    document.querySelectorAll('source[data-audio-src]').forEach(function(el) {
        if (!token) return;
        var resolved = el.getAttribute('data-audio-src') + '?token=' + encodeURIComponent(token);
        if (el.getAttribute('src') !== resolved) {
            el.setAttribute('src', resolved);
            audioChanged = true;
        }
    });
    document.querySelectorAll('[data-download-src]').forEach(function(el) {
        if (!token) return;
        el.setAttribute('href', el.getAttribute('data-download-src') + '?token=' + encodeURIComponent(token));
    });
    if (audioChanged) {
        document.querySelectorAll('audio.enote-source-audio').forEach(function(audio) {
            try { audio.load(); } catch (_) {}
        });
    }
    // Select thư mục nằm trong mảnh HTMX — mỗi lần đổi #main-area / bảng là select mới rỗng.
    if (typeof fillBulkFolderSelect === 'function') {
        fillBulkFolderSelect();
    }
});

// Sau khi đổi mảnh LỚN, đưa tiêu điểm vào vùng mới để người dùng bàn phím/trình đọc màn hình
// biết nội dung đã đổi (đo 01/10/2026: tiêu điểm rơi về <body> sau khi mở cuộc họp).
document.addEventListener('htmx:afterSwap', (event) => {
    const target = event.detail && event.detail.target;
    if (!target || !target.id) return;
    // Mảnh bảng do máy chủ trả về có thể tô sáng nhầm tab nguồn (máy chủ không biết trạng thái
    // đang lọc) — vẽ lại theo trạng thái thật sau mỗi lần đổi mảnh.
    if (target.id === 'meetings-table-region' && window.enotePaintSourceTabs) window.enotePaintSourceTabs();
    let focusTarget = null;
    if (target.id === 'main-area') {
        focusTarget = target.querySelector('.detail-back-btn') || target.querySelector('h1, h2, .page-title-text');
    } else if (target.id === 'meetings-table-region') {
        focusTarget = target.querySelector('.table-filter-count, .card-title, h2') || target;
    }
    if (focusTarget) {
        focusTarget.setAttribute('tabindex', '-1');
        focusTarget.focus({ preventScroll: true });
    }
});

// ── Recording & Transcript ────────────────────────────────────
function logout() {
    clearToken();
    localStorage.removeItem('enote_user');
    window.location.reload();
}

let audioContext, mediaStream, workletNode, ws, mediaRecorder;
let recordingChunks = [];
let lastSpeaker = '';
let turnBlockTextEl = null; // text node of current speaker's merged block
let bufferLiveLine = null;  // inline in-progress line for buffer_text
let liveHeaderEl = null;    // sticky current-speaker header
let autoScrollEnabled = true; // user cuộn lên đọc = tắt auto-scroll tạm thời
let isStopping = false;
let isPaused = false;
let pauseStartedAt = 0;
let speakerConfidence = 0; // 0-1, tracks confidence for current speaker
let isSpeakerConfirmed = false; // true when speaker is finalized (Guest-X)
const mainArea = document.getElementById("main-area");
const recorderArea = document.getElementById("recorder-area");
const newMeetingBtn = document.getElementById("new-meeting-btn");
const stopBtn = document.getElementById("stop-btn");

// ── Mời xem: copy link ?watch=<meetingId> ────────────────────
const inviteViewBtn = document.getElementById("invite-view-btn");
if (inviteViewBtn) {
    inviteViewBtn.onclick = () => {
        if (!window.currentMeetingId) { showToast('Chưa có cuộc họp đang chạy', 'error'); return; }
        const token = getToken();
        const url = `${window.location.origin}?watch=${window.currentMeetingId}${token ? '&token=' + encodeURIComponent(token) : ''}`;
        navigator.clipboard.writeText(url).then(
            () => showToast('Đã copy link mời xem', 'success'),
            () => showToast('Không copy được: ' + url, 'error')
        );
    };
}

function updateViewerBadge(count) {
    const badge = document.getElementById('viewer-count-badge');
    if (!badge) return;
    if (count > 0) {
        badge.textContent = count;
        badge.classList.remove('hidden');
    } else {
        badge.classList.add('hidden');
    }
}
const statusText = document.getElementById("status-text");
const transcriptOutput = document.getElementById("transcript-output");
const speakersList = document.getElementById("speakers-list");
const liveCurrentSpeaker = document.getElementById("live-current-speaker");

const recordId = "rec_" + Date.now();
const userId = "admin";

const SPEAKER_PALETTE = [
    'var(--speaker-1)', 'var(--speaker-2)', 'var(--speaker-3)', 'var(--speaker-4)',
    'var(--speaker-5)', 'var(--speaker-6)', 'var(--speaker-7)', 'var(--speaker-8)'
];
function speakerColor(speaker) {
    let hash = 0;
    const s = String(speaker || 'UNKNOWN');
    for (let i = 0; i < s.length; i++) {
        hash = ((hash << 5) - hash) + s.charCodeAt(i);
        hash |= 0;
    }
    return s.startsWith('bg-') ? s : SPEAKER_PALETTE[Math.abs(hash) % SPEAKER_PALETTE.length];
}

function switchTab(mode) {
    const tabs = {
        'mic': document.getElementById('tab-mic'),
        'upload': document.getElementById('tab-upload'),
    };
    const contents = {
        'mic': document.getElementById('content-mic'),
        'upload': document.getElementById('content-upload'),
    };
    const modeTitle = document.getElementById('mode-title');
    const activeClass = 'text-primary';
    Object.values(tabs).forEach(btn => {
        if (btn) {
            btn.classList.remove(activeClass, 'text-dim');
            btn.classList.add('text-dim');
            btn.setAttribute('aria-selected', 'false');
        }
    });
    Object.values(contents).forEach(c => {
        if (c) c.classList.add('hidden');
    });
    if (tabs[mode]) {
        tabs[mode].classList.remove('text-dim');
        tabs[mode].classList.add(activeClass);
        tabs[mode].setAttribute('aria-selected', 'true');
    }
    if (contents[mode]) contents[mode].classList.remove('hidden');
    if (mode === 'mic') {
        modeTitle.innerHTML = '<i aria-hidden=\"true\" class="fas fa-microphone mr-2 text-error"></i>Ghi âm trực tuyến';
        startRecording();
    } else if (mode === 'upload') {
        modeTitle.innerHTML = '<i aria-hidden=\"true\" class="fas fa-file-upload mr-2 text-primary"></i>Xử lý tệp (ASR)';
        if (ws) { try { ws.close(); } catch (e) {} ws = null; }
        if (mediaStream) { mediaStream.getTracks().forEach(t => { try { t.stop(); } catch (e) {} }); mediaStream = null; }
    }
}

function microphoneUnavailableReason() {
    if (!window.isSecureContext && location.hostname !== 'localhost' && location.hostname !== '127.0.0.1') {
        return 'Không thể mở micro. Vui lòng kiểm tra quyền micro hoặc dùng tải tệp.';
    }
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
        return 'Trình duyệt chưa hỗ trợ quyền micro.';
    }
    return '';
}

function showMicrophoneUnavailable(message) {
    statusText.innerHTML = 'Micro: <span class="text-error">Không khả dụng</span>';
    stopBtn.disabled = true;
    transcriptOutput.innerHTML = `
        <div class="border rounded-lg p-6 surface">
            <div class="flex items-center gap-4">
                <i aria-hidden=\"true\" class="fas fa-exclamation-triangle text-xl text-warning mt-1"></i>
                <div>
                    <h4 class="text-lg fw-700 mb-2">Không thể mở micro</h4>
                    <p class="text-sm text-muted">${message}</p>
                    <button onclick="mainArea.classList.remove('hidden'); recorderArea.classList.add('hidden')" class="mt-4 btn btn-primary text-sm">
                        Quay lại
                    </button>
                </div>
            </div>
        </div>`;
    showToast(message, 'error');
}

document.body.addEventListener("startMeeting", (e) => {
    const meetingData = e.detail;
    mainArea.classList.add('hidden');
    recorderArea.classList.remove('hidden');
    document.getElementById('mode-title').innerText = meetingData.title;
    window.currentMeetingId = meetingData.id;
    window.currentConfigId = meetingData.config_id || '';
    // Roster người tham dự (manual speaker turn). HX-Trigger là header
    // ISO-8859-1 nên tên Việt trong header bị hỏng — luôn fetch JSON.
    window.currentAttendees = [];
    renderSpeakerRoster();
    fetch(`/api/meetings/${meetingData.id}/attendees`, { headers: { Authorization: `Bearer ${getToken()}` } })
        .then(r => r.ok ? r.json() : [])
        .then(list => {
            if (!Array.isArray(list) || !list.length) return;
            window.currentAttendees = list.map(a => ({ name: a.display_name, id: a.user_id || 0 }));
            renderSpeakerRoster();
        })
        .catch(() => {});
    if (inviteViewBtn) inviteViewBtn.classList.remove('hidden');
    switchTab('mic');
    enoteRealtimeLoadNotes();
});

// ── Manual speaker turn: roster + chuyển mic ─────────────────
function renderSpeakerRoster() {
    const wrap = document.getElementById('speaker-roster-wrap');
    if (!wrap) return;
    const roster = document.getElementById('speaker-roster');
    if (!window.currentAttendees || !window.currentAttendees.length) {
        wrap.classList.add('hidden');
        return;
    }
    wrap.classList.remove('hidden');
    roster.innerHTML = '';
    window.currentAttendees.forEach((att, idx) => {
        const chip = document.createElement('button');
        chip.type = 'button';
        chip.className = 'attendee-chip';
        chip.dataset.speaker = att.name;
        chip.style.setProperty('--chip-color', `var(--speaker-${(idx % 8) + 1})`);
        chip.innerHTML = `<span class="attendee-dot"></span>${enoteEscapeHtml(att.name)}`;
        chip.onclick = () => selectManualSpeaker(att.name);
        roster.appendChild(chip);
    });
}

function enoteEscapeHtml(s) {
    return String(s).replace(/[&<>"']/g, ch => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[ch]));
}

function selectManualSpeaker(name) {
    if (!ws || ws.readyState !== WebSocket.OPEN) {
        showToast('Chưa kết nối ghi âm', 'error');
        return;
    }
    ws.send(JSON.stringify({ type: 'speaker_change', speaker_name: name }));
    // ACK sẽ đến từ server; highlight tạm ngay để UI phản hồi tức thì
    markActiveAttendee(name);
}

function markActiveAttendee(name) {
    document.querySelectorAll('.attendee-chip').forEach(chip => {
        chip.classList.toggle('active', chip.dataset.speaker === name);
    });
    const label = document.getElementById('live-current-speaker');
    if (label) label.textContent = name;
}

function prettySpeakerLabel(speaker) {
    if (!speaker) return '--';
    const m = speaker.match(/^SPEAKER_(\d+)$/i);
    if (m) return 'Người nói ' + parseInt(m[1], 10);
    return speaker;
}

function appendTurnSummary(speaker, summary, turnId) {
    if (!summary) return;
    const panel = document.getElementById('turn-summary-panel');
    const list = document.getElementById('turn-summary-list');
    if (!panel || !list) return;
    panel.classList.remove('hidden');
    const item = document.createElement('div');
    item.className = 'turn-summary-item';
    if (turnId !== undefined && turnId !== null) item.dataset.turnId = String(turnId);
    const time = new Date().toLocaleTimeString('vi-VN', { hour: '2-digit', minute: '2-digit' });
    item.innerHTML = `<span class="turn-summary-speaker">${enoteEscapeHtml(prettySpeakerLabel(speaker))}</span>` +
        `<span class="turn-summary-time font-mono">${time}</span>` +
        `<p class="m-0">${enoteEscapeHtml(summary)}</p>`;
    list.appendChild(item);

    // Summary push bất đồng bộ (AI turn ngắn có thể xong trước turn dài).
    // Sắp xếp theo turn_id để panel luôn đúng thứ tự thời gian thực, không
    // bị lộn xộn như prepend.
    const items = Array.from(list.querySelectorAll('.turn-summary-item'));
    items.sort((a, b) => {
        const aid = parseInt(a.dataset.turnId || '0', 10);
        const bid = parseInt(b.dataset.turnId || '0', 10);
        return aid - bid;
    });
    items.forEach(el => list.appendChild(el));
}

const SECRETARY_ICONS = {
    no_action_items: 'fa-clipboard-question',
    repetition: 'fa-clone',
    time_check: 'fa-clock',
    agenda_hint: 'fa-list-check',
};

function appendSecretaryInsight(kind, text) {
    if (!text) return;
    const panel = document.getElementById('secretary-panel');
    const list = document.getElementById('secretary-list');
    if (!panel || !list) return;
    panel.classList.remove('hidden');
    const item = document.createElement('div');
    item.className = 'secretary-item';
    const icon = SECRETARY_ICONS[kind] || 'fa-lightbulb';
    const time = new Date().toLocaleTimeString('vi-VN', { hour: '2-digit', minute: '2-digit' });
    item.innerHTML = `<div class="secretary-head"><i aria-hidden=\"true\" class="fas ${icon}"></i><span class="font-mono">${time}</span></div>` +
        `<p class="m-0">${enoteEscapeHtml(text)}</p>`;
    list.prepend(item);
}

newMeetingBtn.onclick = () => {};

async function startRecording() {
    isStopping = false; // reset cờ chặn audio từ lần stop trước, nếu không cuộc họp mới sẽ không đẩy tín hiệu
    // W11 — phiên ghi mới: đếm lại từ 0 và lấy mốc thời gian bắt đầu.
    recordSeq = 0;
    recordStartMs = performance.now();
    isPaused = false;
    pauseStartedAt = 0;
    const pauseBtn0 = document.getElementById('pause-btn');
    if (pauseBtn0) { pauseBtn0.classList.remove('hidden'); pauseBtn0.disabled = false; setPauseBtnUI(false); }
    wsReconnectAttempts = 0; // phiên mới: reset bộ đếm reconnect
    stopBtn.disabled = false;
    if (workletNode) {
        try { workletNode.port.postMessage({ type: "stop" }); } catch (e) {}
        try { workletNode.disconnect(); } catch (e) {}
        workletNode = null;
    }
    if (mediaStream) {
        mediaStream.getTracks().forEach(t => { try { t.stop(); } catch (e) {} });
        mediaStream = null;
    }
    if (audioContext && audioContext.state !== "closed") {
        try { audioContext.close(); } catch (e) {}
        audioContext = null;
    }
    if (ws) { try { ws.close(); } catch (e) {} ws = null; }
    recordingChunks = [];
    lastSpeaker = '';
    turnBlockTextEl = null;
    bufferLiveLine = null;
    liveHeaderEl = null;
    autoScrollEnabled = true;
    resetAudioMeter();
    document.getElementById('rec-indicator').classList.remove('hidden');
    document.getElementById('transcript-output').innerHTML =
        '<p class="text-dim text-center transcript-hint" style="margin-top:5rem">Bắt đầu nói để thấy nội dung…</p>';
    document.getElementById('speakers-list').innerHTML = '';
    document.getElementById('live-current-speaker').textContent = '--';
    document.getElementById('debug-latency').textContent = '--';
    document.getElementById('vad-prob').textContent = '--';

    const unavailableReason = microphoneUnavailableReason();
    if (unavailableReason) { showMicrophoneUnavailable(unavailableReason); return; }
    try {
        mediaStream = await navigator.mediaDevices.getUserMedia({
            audio: { channelCount: 1, echoCancellation: false, noiseSuppression: false, autoGainControl: false },
        });
        enoteRecStart = Date.now();
        if (enoteRecTimer) clearInterval(enoteRecTimer);
        enoteRealtimeUpdateTimer();
        enoteRecTimer = setInterval(enoteRealtimeUpdateTimer, 1000);
        startLocalRecordingArchive(mediaStream);
        connectWebSocket();
        audioContext = new AudioContext({ sampleRate: 16000 });
        await audioContext.audioWorklet.addModule("/audio_processor_worklet.js");
        workletNode = new AudioWorkletNode(audioContext, "audio-capture-processor", {
            channelCount: 1,
            channelCountMode: "explicit",
            channelInterpretation: "speakers"
        });
        workletNode.port.postMessage({ type: "start" });
        workletNode.port.onmessage = (e) => {
            if (e.data.type === "audio" && !isStopping && !isPaused) {
                audioDiagLog(e.data.data, e.data.channels);
                if (ws && ws.readyState === WebSocket.OPEN) {
                    sendBinaryAudio(e.data.data);
                    updateAudioMeter(e.data.data);
                }
            }
        };
        const source = audioContext.createMediaStreamSource(mediaStream);
        source.connect(workletNode);
        // Workaround Chromium 1016104: recording-only graphs get silence.
        const silentGain = audioContext.createGain();
        silentGain.gain.value = 0;
        workletNode.connect(silentGain);
        silentGain.connect(audioContext.destination);
    } catch (err) {
        showToast('Không mở được micro: ' + err.message, 'error');
        statusText.textContent = 'Chưa ghi âm — kiểm tra quyền micro hoặc tải tệp âm thanh.';
        stopLocalAudio();
    }
}

function pickRecordingMimeType() {
    const candidates = ['audio/webm;codecs=opus', 'audio/webm', 'audio/ogg;codecs=opus', 'audio/ogg'];
    return candidates.find(type => window.MediaRecorder && MediaRecorder.isTypeSupported(type)) || '';
}

function extensionFromMimeType(type) {
    if (type.includes('ogg')) return 'ogg';
    if (type.includes('webm')) return 'webm';
    return 'webm';
}

function idbOpenBackup() {
    return new Promise((resolve, reject) => {
        const req = indexedDB.open('enote-backup', 1);
        req.onupgradeneeded = () => req.result.createObjectStore('chunks');
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error);
    });
}

async function idbBackupPut(meetingId, idx, blob) {
    if (!meetingId || !blob) return;
    try {
        const db = await idbOpenBackup();
        await new Promise((resolve, reject) => {
            const tx = db.transaction('chunks', 'readwrite');
            tx.objectStore('chunks').put(blob, meetingId + ':' + idx);
            tx.oncomplete = resolve;
            tx.onerror = () => reject(tx.error);
        });
        db.close();
    } catch (_) {
        if (!window.enoteBackupWarningShown) {
            window.enoteBackupWarningShown = true;
            showToast('Không lưu được bản dự phòng trên thiết bị. Giữ trang mở và bấm Dừng để tải bản ghi lên.', 'warning');
        }
    }
}

async function idbBackupClear(meetingId) {
    if (!meetingId) return;
    try {
        const db = await idbOpenBackup();
        const keys = await new Promise((resolve, reject) => {
            const tx = db.transaction('chunks', 'readonly');
            const req = tx.objectStore('chunks').getAllKeys();
            req.onsuccess = () => resolve(req.result || []);
            req.onerror = () => reject(req.error);
        });
        const own = keys.filter(k => String(k).split(':')[0] === String(meetingId));
        if (own.length) {
            await new Promise((resolve, reject) => {
                const tx = db.transaction('chunks', 'readwrite');
                own.forEach(k => tx.objectStore('chunks').delete(k));
                tx.oncomplete = resolve;
                tx.onerror = () => reject(tx.error);
            });
        }
        db.close();
    } catch (_) {}
}

async function idbBackupGroups() {
    const groups = {};
    try {
        const db = await idbOpenBackup();
        const rows = await new Promise((resolve, reject) => {
            const tx = db.transaction('chunks', 'readonly');
            const store = tx.objectStore('chunks');
            const req = store.getAllKeys();
            req.onsuccess = () => resolve(req.result || []);
            req.onerror = () => reject(req.error);
        });
        for (const k of rows) {
            const mid = String(k).split(':')[0];
            const idx = parseInt(String(k).split(':')[1], 10);
            const blob = await new Promise((resolve, reject) => {
                const tx = db.transaction('chunks', 'readonly');
                const req = tx.objectStore('chunks').get(k);
                req.onsuccess = () => resolve(req.result);
                req.onerror = () => reject(req.error);
            });
            if (blob) (groups[mid] = groups[mid] || []).push({ idx, blob });
        }
        db.close();
    } catch (_) {}
    Object.values(groups).forEach(g => g.sort((a, b) => a.idx - b.idx));
    return groups;
}

async function idbRecoverBackup(meetingId, chunks) {
    const blobs = chunks.map(c => c.blob);
    const blob = new Blob(blobs, { type: blobs[0].type || 'audio/webm' });
    try {
        await uploadRealtimeRecording(blob, meetingId);
        await idbBackupClear(meetingId);
        showToast('Đã khôi phục và upload bản ghi dang dở (cuộc họp #' + meetingId + ')', 'success');
    } catch (err) {
        showToast('Khôi phục thất bại: ' + err.message, 'error');
    }
}

let backupScanInProgress = false;
async function idbScanBackups() {
    if (!('indexedDB' in window) || backupScanInProgress || (mediaRecorder && mediaRecorder.state !== 'inactive')) return;
    backupScanInProgress = true;
    try {
    const groups = await idbBackupGroups();
    const ids = Object.keys(groups);
    if (!ids.length) return;
    const total = ids.reduce((n, id) => n + groups[id].length, 0);
    const ok = await confirmDialog(
        'Phát hiện ' + total + ' đoạn ghi âm chưa upload (' + ids.length + ' cuộc họp). Khôi phục ngay?',
        { confirmText: 'Khôi phục' }
    );
    if (!ok) return;
    for (const id of ids) await idbRecoverBackup(id, groups[id]);
    } finally { backupScanInProgress = false; }
}

function startLocalRecordingArchive(stream) {
    recordingChunks = [];
    const meetingId = window.currentMeetingId;
    window.enoteBackupWarningShown = false;
    if (!window.MediaRecorder) { showToast('Trình duyệt chưa hỗ trợ lưu bản ghi âm.', 'error'); return; }
    try {
        const mimeType = pickRecordingMimeType();
        mediaRecorder = new MediaRecorder(stream, mimeType ? { mimeType } : undefined);
        const archive = mediaRecorder;
        archive.backupWrites = idbBackupClear(meetingId);
        let chunkIdx = 0;
        mediaRecorder.ondataavailable = (event) => {
            if (event.data && event.data.size > 0) {
                recordingChunks.push(event.data);
                const idx = chunkIdx++;
                archive.backupWrites = archive.backupWrites.then(() => idbBackupPut(meetingId, idx, event.data));
            }
        };
        mediaRecorder.start(1000);
    } catch (err) {
        mediaRecorder = null;
        showToast('Không khởi tạo được lưu bản ghi: ' + err.message, 'error');
    }
}

function stopLocalRecordingArchive() {
    return new Promise((resolve) => {
        if (!mediaRecorder || mediaRecorder.state === 'inactive') { resolve(null); return; }
        mediaRecorder.onstop = async () => {
            const archive = mediaRecorder;
            const mimeType = mediaRecorder.mimeType || 'audio/webm';
            const blob = new Blob(recordingChunks, { type: mimeType });
            await archive.backupWrites;
            mediaRecorder = null;
            recordingChunks = [];
            resolve(blob.size > 0 ? blob : null);
        };
        mediaRecorder.stop();
    });
}

async function uploadRealtimeRecording(blob, meetingId = window.currentMeetingId) {
    if (!blob || !blob.size || !meetingId) throw new Error('Không có bản ghi âm để lưu');
    const mimeType = blob.type || 'audio/webm';
    const ext = extensionFromMimeType(mimeType);
    const safeTitle = (document.getElementById('mode-title').innerText || 'ghi-am').replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '').slice(0, 60) || 'ghi-am';
    const stamp = new Date().toISOString().slice(0, 19).replace('T', '-').replace(/:/g, '');
    const formData = new FormData();
    formData.append('meeting_id', meetingId);
    formData.append('file', blob, `ban-ghi-${meetingId}-${safeTitle}-${stamp}.${ext}`);
    const res = await fetch('/api/files/upload', {
        method: 'POST',
        headers: { 'Authorization': getToken() ? 'Bearer ' + getToken() : '' },
        body: formData
    });
    if (!res.ok) throw new Error(await res.text() || 'Không lưu được bản ghi âm');
}

// ── Auto-reconnect: mạng giật không được phép mất cả phiên ──
let wsReconnectAttempts = 0;
const WS_RECONNECT_MAX = 6;

function scheduleWsReconnect() {
    if (isStopping || !window.currentMeetingId) return;
    if (wsReconnectAttempts >= WS_RECONNECT_MAX) {
        showToast('Mất kết nối lâu — bấm Dừng rồi ghi âm lại để tiếp tục.', 'error');
        return;
    }
    const delay = Math.min(1000 * 2 ** wsReconnectAttempts, 10000);
    wsReconnectAttempts++;
    statusText.innerHTML = `Kết nối: <span class="text-amber-500">Đang thử lại ${wsReconnectAttempts}/${WS_RECONNECT_MAX} sau ${delay / 1000}s…</span>`;
    setTimeout(() => {
        if (!isStopping && (!ws || ws.readyState === WebSocket.CLOSED)) connectWebSocket();
    }, delay);
}

function connectWebSocket() {
    const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    const configParam = window.currentConfigId ? `&config_id=${window.currentConfigId}` : '';
    const tokenParam = getToken() ? `&token=${encodeURIComponent(getToken())}` : '';
    ws = new WebSocket(`${protocol}//${window.location.host}/api/ws/transcribe?meeting_id=${window.currentMeetingId || 1}${configParam}${tokenParam}`);
    ws.onopen = () => {
        const wasReconnect = wsReconnectAttempts > 0;
        wsReconnectAttempts = 0;
        statusText.innerHTML = 'Kết nối: <span class="text-success">Đã thông</span>';
        // Phiên mới = state Go/Python reset. Khôi phục chế độ chuyển mic
        // thủ công nếu trước đó đang chọn một speaker.
        if (wasReconnect) {
            showToast('Đã nối lại kết nối ghi âm', 'success');
            const activeChip = document.querySelector('.attendee-chip.active');
            if (activeChip && ws && ws.readyState === WebSocket.OPEN) {
                ws.send(JSON.stringify({ type: 'speaker_change', speaker_name: activeChip.dataset.speaker }));
            }
        }
    };
    ws.onmessage = (e) => handleMessage(JSON.parse(e.data));
    ws.onclose = function () {
        // Sự kiện close của socket CŨ đến muộn sau khi ws đã bị thay thế
        // (startRecording tạo socket mới) — bỏ qua để không tự nối lại oan.
        if (this !== ws) return;
        statusText.innerHTML = 'Kết nối: <span class="text-error">Ngắt kết nối</span>';
        resetAudioMeter();
        if (bufferLiveLine) { bufferLiveLine.remove(); bufferLiveLine = null; }
        scheduleWsReconnect();
    };
}

let packetCount = 0;
const wavePeaks = [];
const WAVE_PEAK_CAP = 1200;

function renderWaveStrip() {
    const cv = document.getElementById('wave-strip');
    if (!cv) return;
    const ctx = cv.getContext('2d');
    ctx.clearRect(0, 0, cv.width, cv.height);
    if (!wavePeaks.length) return;
    const n = wavePeaks.length;
    const barW = Math.max(1, cv.width / WAVE_PEAK_CAP);
    ctx.fillStyle = '#5eead4';
    for (let i = 0; i < n; i++) {
        const h = Math.max(2, Math.min(1, wavePeaks[i]) * cv.height);
        ctx.fillRect(i * barW, (cv.height - h) / 2, barW, h);
    }
}

function updateAudioMeter(float32Array) {
    packetCount++;
    const el = document.getElementById('packet-count');
    if (el) el.textContent = packetCount + ' pkt';
    const meter = document.getElementById('vu-meter');
    if (!meter) return;
    let sum = 0;
    for (let i = 0; i < float32Array.length; i++) sum += float32Array[i] * float32Array[i];
    const rms = Math.sqrt(sum / float32Array.length);
    wavePeaks.push(rms);
    if (wavePeaks.length > WAVE_PEAK_CAP) wavePeaks.splice(0, wavePeaks.length - WAVE_PEAK_CAP);
    renderWaveStrip();
    const level = Math.min(1, rms * 4);
    const bars = meter.children;
    const active = Math.round(level * bars.length);
    const colors = [
        getComputedStyle(document.body).getPropertyValue('--vu-1'),
        getComputedStyle(document.body).getPropertyValue('--vu-2'),
        getComputedStyle(document.body).getPropertyValue('--vu-3'),
        getComputedStyle(document.body).getPropertyValue('--vu-4'),
        getComputedStyle(document.body).getPropertyValue('--vu-5')
    ].map(c => c.trim());
    // Cột cao cố định (khung 18px); mức âm lượng thể hiện bằng scaleY ⇒ thuộc tính composite,
    // không còn layout lại khối ghi âm ở mỗi gói âm thanh. Bỏ ghi className mỗi khung hình.
    const VU_BASE_H = 18;
    for (let i = 0; i < bars.length; i++) {
        const h = 3 + (i / bars.length) * 14;
        bars[i].style.transform = 'scaleY(' + (h / VU_BASE_H).toFixed(3) + ')';
        bars[i].style.background = i < active ? colors[Math.min(Math.floor(i / 2), colors.length - 1)] : 'var(--border)';
    }
}

function sendBinaryAudio(float32Array, finalized = false) {
    const pcmData = new Int16Array(float32Array.length);
    for (let i = 0; i < float32Array.length; i++)
        pcmData[i] = Math.max(-1, Math.min(1, float32Array[i])) * 0x7fff;
    const metadata = { sampleRate: 16000, user_id: userId, record_id: recordId, finalized };
    const metaJson = JSON.stringify(metadata);
    const metaArr = new TextEncoder().encode(metaJson);
    const metaLen = metaArr.length;
    const combined = new ArrayBuffer(4 + metaLen + pcmData.byteLength);
    const view = new DataView(combined);
    view.setUint32(0, metaLen, true);
    new Uint8Array(combined, 4).set(metaArr);
    new Uint8Array(combined, 4 + metaLen).set(new Uint8Array(pcmData.buffer));
    ws.send(combined);
}

let audioDiagCount = 0;

function audioDiagLog(float32Array, channels) {
    if (++audioDiagCount % 25 !== 0) return;
    let peak = 0, sum = 0;
    const n = Math.min(float32Array.length, 16);
    const first16 = [];
    for (let i = 0; i < float32Array.length; i++) {
        const v = float32Array[i];
        const a = Math.abs(v);
        if (a > peak) peak = a;
        sum += v * v;
        if (i < n) first16.push(v.toFixed(4));
    }
    const rms = Math.sqrt(sum / Math.max(float32Array.length, 1));
    console.log(`[AUDIO-DIAG] browser len=${float32Array.length} ch=${channels} peak=${peak.toFixed(4)} rms=${rms.toFixed(4)} first16=[${first16.join(',')}]`);
}

function resetAudioMeter() {
    const ri = document.getElementById('rec-indicator');
    if (ri) ri.classList.add('hidden');
    packetCount = 0;
    wavePeaks.length = 0;
    renderWaveStrip();
    const el = document.getElementById('packet-count');
    if (el) el.textContent = '0 pkt';
    const meter = document.getElementById('vu-meter');
    if (!meter) return;
    for (let i = 0; i < meter.children.length; i++) {
        meter.children[i].style.background = 'var(--border)';
        meter.children[i].style.transform = 'scaleY(0.222)';   // 4/18 = sàn 4px như bản cũ
    }
}

function sendFinalizationFrame() {
    if (!ws || ws.readyState !== WebSocket.OPEN) return false;
    sendBinaryAudio(new Float32Array(0), true);
    return true;
}

function stopLocalAudio() {
    if (workletNode) {
        workletNode.port.postMessage({ type: "stop" });
        workletNode.disconnect();
        workletNode = null;
    }
    if (mediaStream) {
        mediaStream.getTracks().forEach(t => t.stop());
        mediaStream = null;
    }
    if (audioContext && audioContext.state !== "closed") { audioContext.close(); }
    audioContext = null;
    resetAudioMeter();
}

function updateLiveHeader(speaker, color, force) {
    if (!transcriptOutput) return;
    if (!liveHeaderEl) {
        liveHeaderEl = document.createElement('div');
        liveHeaderEl.className = 'ts-live-header hidden';
        liveHeaderEl.innerHTML = `
            <span class="ts-live-dot"></span>
            <div class="speaker-avatar" style="background:var(--primary)">?</div>
            <div>
                <div class="ts-live-header-name">--</div>
                <div class="ts-live-header-sub">Đang nói</div>
            </div>`;
        transcriptOutput.prepend(liveHeaderEl);
    }
    if (force || speaker !== lastSpeaker) {
        if (speaker) {
            const c = color || speakerColor(speaker);
            const num = speaker.split('_')[1] || (speaker.trim() ? speaker.trim().slice(0,1).toUpperCase() : '?');
            liveHeaderEl.classList.remove('hidden');
            const av = liveHeaderEl.querySelector('.speaker-avatar');
            av.style.background = c;
            av.textContent = num;
            liveHeaderEl.querySelector('.ts-live-header-name').textContent = speaker;
            
            // Azure-like: Show muted style for Unknown/partial speaker
            if (isSpeakerConfirmed) {
                liveHeaderEl.classList.remove('ts-live-header-unknown');
                liveHeaderEl.querySelector('.ts-live-header-sub').textContent = 'Đang nói';
            } else {
                liveHeaderEl.classList.add('ts-live-header-unknown');
                liveHeaderEl.querySelector('.ts-live-header-sub').textContent = 'Đang nhận diện…';
            }
        } else {
            liveHeaderEl.classList.add('hidden');
        }
    }
}

function tsBubbleEl(speaker, text, time, isBuffer) {
    const c = speakerColor(speaker);
    const num = speaker.split('_')[1] || (speaker.trim() ? speaker.trim().slice(0,1).toUpperCase() : 'U');
    const row = document.createElement('div');
    row.className = 'ts-bubble-row animate-fade-in';
    const lineTs = enoteLineSeconds(time);
    if (lineTs !== null) row.dataset.ts = lineTs;
    
    if (!isSpeakerConfirmed && !isBuffer) {
        row.classList.add('ts-bubble-unknown');
    }
    
    const bubble = document.createElement('div');
    bubble.className = 'ts-bubble' + (isBuffer ? ' ts-bubble-buffer' : '');
    if (!isSpeakerConfirmed && !isBuffer) {
        bubble.classList.add('ts-bubble-unknown');
    }
    bubble.textContent = text;
    const main = document.createElement('div');
    main.className = 'ts-bubble-main';
    main.innerHTML = `
        <div class="ts-bubble-meta">
            <span class="ts-bubble-name">${isSpeakerConfirmed ? enoteEscapeHtml(speaker || '—') : 'Đang nhận diện…'}</span>
            <span class="ts-bubble-time">${time || ''}</span>
        </div>`;
    main.appendChild(bubble);
    const avatar = document.createElement('div');
    avatar.className = 'ts-bubble-avatar';
    avatar.style.background = isSpeakerConfirmed ? c : 'var(--text-dim)';
    avatar.textContent = isSpeakerConfirmed ? num : '?';
    row.appendChild(avatar);
    row.appendChild(main);
    return row;
}

function handleMessage(data) {
    // ACK chuyển mic: xóa buffer live (pending đã flush), highlight chip,
    // cập nhật label "Đang nói" NGAY — không đợi text mới từ ASR.
    if (data.type === 'speaker_changed') {
        if (bufferLiveLine) { bufferLiveLine.remove(); bufferLiveLine = null; }
        isSpeakerConfirmed = true;
        markActiveAttendee(data.speaker);
        if (liveCurrentSpeaker) liveCurrentSpeaker.innerText = data.speaker;
        if (liveHeaderEl && data.speaker) {
            liveHeaderEl.classList.remove('hidden');
            updateLiveHeader(data.speaker, null, true);
        }
        if (typeof data.viewers === 'number') updateViewerBadge(data.viewers);
        return;
    }
    if (data.auto_turn_boundary && data.auto_speaker) {
        isSpeakerConfirmed = false;
        if (liveCurrentSpeaker) liveCurrentSpeaker.innerText = data.auto_speaker;
        updateLiveHeader(data.auto_speaker, null, true);
        lastSpeaker = data.auto_speaker;
        if (bufferLiveLine) { bufferLiveLine.remove(); bufferLiveLine = null; }
        if (turnBlockTextEl) turnBlockTextEl = null;
    }
    if (data.type === 'turn_summary') {
        appendTurnSummary(data.speaker, data.summary, data.turn_id);
        return;
    }
    if (data.type === 'secretary_insight') {
        appendSecretaryInsight(data.kind, data.text);
        return;
    }
    if (data.type === 'error') {
        showToast(data.error || 'Lỗi', 'error');
        return;
    }
    if (data.speakers) {
        speakersList.innerHTML = [...new Set(data.speakers.map(s => s.speaker))].map(s => {
            const c = speakerColor(s);
            return `<div class="flex items-center gap-3 p-2 rounded" style="background:var(--surface-alt)">
                <div class="speaker-avatar speaker-avatar-sm" style="background:${c}">${s.split('_')[1] || 'U'}</div>
                <span class="text-xs fw-700">${s}</span>
                <div class="ml-auto" style="width:0.5rem;height:0.5rem;border-radius:50%;background:var(--success)"></div>
            </div>`;
        }).join('');
    }
    if (data.lines && data.lines.length > 0) {
        if (transcriptOutput.querySelector('.transcript-hint, p.italic')) {
            transcriptOutput.innerHTML = '';
            bufferLiveLine = null;
            turnBlockTextEl = null;
            liveHeaderEl = null;
            lastSpeaker = '';
        }
        const lastLine = data.lines[data.lines.length - 1];
        isSpeakerConfirmed = true;
        updateLiveHeader(lastLine.speaker, null, false);
        data.lines.forEach(line => {
            const sameAsPrev = line.speaker === lastSpeaker && turnBlockTextEl;
            if (!sameAsPrev) {
                lastSpeaker = line.speaker;
                const row = tsBubbleEl(line.speaker, line.text, line.beg, false);
                const blockTs = enoteLineSeconds(line.beg);
                if (blockTs !== null) row.dataset.ts = blockTs;
                transcriptOutput.insertBefore(row, bufferLiveLine);
                turnBlockTextEl = row.querySelector('.ts-bubble');
            } else if (turnBlockTextEl) {
                turnBlockTextEl.textContent += ' ' + line.text;
            }
            if (liveCurrentSpeaker) liveCurrentSpeaker.innerText = line.speaker || '--';
        });
    }
    if (data.idle_break) {
        if (bufferLiveLine) { bufferLiveLine.remove(); bufferLiveLine = null; }
        const now = new Date();
        const ts = now.toLocaleTimeString('vi-VN', { hour: '2-digit', minute: '2-digit' });
        const idle = document.createElement('div');
        idle.className = 'ts-bubble-idle';
        idle.textContent = '⏸ ' + ts;
        transcriptOutput.appendChild(idle);
    }
    if (data.buffer_transcription) {
        if (!bufferLiveLine) {
            isSpeakerConfirmed = false;
            bufferLiveLine = tsBubbleEl(lastSpeaker || 'Đang nói', '', '', true);
            transcriptOutput.appendChild(bufferLiveLine);
        }
        const bubble = bufferLiveLine.querySelector('.ts-bubble');
        if (bubble) bubble.textContent = data.buffer_transcription;
    } else if (bufferLiveLine) {
        bufferLiveLine.remove();
        bufferLiveLine = null;
    }
    maybeAutoScroll();
}

function maybeAutoScroll() {
    const nearBottom = transcriptOutput.scrollHeight - transcriptOutput.scrollTop - transcriptOutput.clientHeight < 140;
    if (autoScrollEnabled && !nearBottom) {
        transcriptOutput.scrollTop = transcriptOutput.scrollHeight;
    }
    const btn = document.getElementById('jump-to-live');
    const showBtn = !(transcriptOutput.scrollHeight - transcriptOutput.scrollTop - transcriptOutput.clientHeight < 140);
    btn.classList.toggle('visible', showBtn);
}

function jumpToLive() {
    autoScrollEnabled = true;
    transcriptOutput.scrollTop = transcriptOutput.scrollHeight;
    document.getElementById('jump-to-live').classList.remove('visible');
}

transcriptOutput.addEventListener('scroll', () => {
    const btn = document.getElementById('jump-to-live');
    if (!btn) return;
    const nearBottom = transcriptOutput.scrollHeight - transcriptOutput.scrollTop - transcriptOutput.clientHeight < 140;
    btn.classList.toggle('visible', !nearBottom);
    // User cuộn lên khỏi đáy = tắt auto-scroll; về đáy = bật lại
    autoScrollEnabled = nearBottom;
});

// ── Pause/Resume: 1 file liền mạch, timer và note bám theo nội dung ──
function setPauseBtnUI(paused) {
    const btn = document.getElementById('pause-btn');
    if (!btn) return;
    btn.innerHTML = paused ? '<i aria-hidden=\"true\" class="fas fa-play"></i> Tiếp tục' : '<i aria-hidden=\"true\" class="fas fa-pause"></i> Tạm dừng';
}

async function postGapMarkerNote(gapSec) {
    if (!window.currentMeetingId) return;
    const token = getToken();
    try {
        await fetch('/api/meetings/' + window.currentMeetingId + '/notes', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': token ? 'Bearer ' + token : ''
            },
            body: JSON.stringify({ timestamp: enoteRealtimeElapsed(), content: '[Tạm dừng ' + gapSec + 's — tiếp tục]' })
        });
        enoteRealtimeLoadNotes();
    } catch (_) { /* mốc ngắt là phụ, không chặn resume */ }
}

function togglePauseRecording() {
    if (isStopping || !window.currentMeetingId) return;
    if (!isPaused) {
        isPaused = true;
        pauseStartedAt = Date.now();
        try { if (mediaRecorder && mediaRecorder.state === 'recording') mediaRecorder.pause(); } catch (_) {}
        document.body.classList.add('rec-paused');
        setPauseBtnUI(true);
        statusText.innerHTML = 'Kết nối: <span class="text-amber-500">Tạm dừng</span>';
        showToast('Đã tạm dừng — bấm Tiếp tục để ghi tiếp', 'warning');
    } else {
        const gapSec = Math.max(1, Math.round((Date.now() - pauseStartedAt) / 1000));
        if (enoteRecStart !== null) enoteRecStart += (Date.now() - pauseStartedAt);
        try { if (mediaRecorder && mediaRecorder.state === 'paused') mediaRecorder.resume(); } catch (_) {}
        isPaused = false;
        document.body.classList.remove('rec-paused');
        setPauseBtnUI(false);
        statusText.innerHTML = 'Kết nối: <span class="text-success">Đã thông</span>';
        postGapMarkerNote(gapSec);
    }
}

// ── W12 (giao diện): đặt người phụ trách và hạn cho một việc được giao ──
//
// Hạn gửi dạng GIỜ ĐỊA PHƯƠNG (datetime-local) kèm múi giờ IANA; máy chủ diễn giải theo
// đúng múi giờ đó rồi lưu UTC. Gửi kèm múi giờ vì trình duyệt không tự quy đổi được một
// múi giờ bất kỳ sang offset.

function enoteActionItemPayloadFor(form) {
    const payload = {};
    const assignee = form.querySelector('[data-field="assignee"]');
    const due = form.querySelector('[data-field="due"]');
    const tz = form.querySelector('[data-field="tz"]');
    if (assignee && assignee.value) payload.assignee_id = parseInt(assignee.value, 10);
    if (assignee && !assignee.value) payload.clear_assignee = true;
    if (due && due.value) payload.due_at = due.value;
    if (tz && tz.value) payload.due_timezone = tz.value;
    return payload;
}

function enoteReloadActionItems(form) {
    const meetingId = form && form.dataset ? parseInt(form.dataset.meetingId, 10) : 0;
    if (!meetingId) return;
    htmx.ajax('GET', '/api/meetings/' + meetingId + '/action-items', { target: '#action-items-content' });
}

function enoteSendActionItemPatch(button, payload, successMessage) {
    const form = button.closest('.action-edit-form');
    if (!form) return;
    const actionId = parseInt(form.dataset.actionId, 10);
    if (!actionId) return;
    button.disabled = true;
    fetchWithAuth('/api/action-items/' + actionId, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
    }).then((r) => {
        button.disabled = false;
        if (r.ok) {
            showToast(successMessage, 'success');
            enoteReloadActionItems(form);
        } else {
            return r.json().then((body) => {
                showToast((body && (body.error || body.message)) || 'Không lưu được.', 'error');
            }).catch(() => showToast('Không lưu được.', 'error'));
        }
    });
}

function enoteSaveActionItem(button) {
    const form = button.closest('.action-edit-form');
    if (!form) return;
    enoteSendActionItemPatch(button, enoteActionItemPayloadFor(form), 'Đã lưu người phụ trách và hạn.');
}

function enoteClearActionItemDue(button) {
    const form = button.closest('.action-edit-form');
    if (!form) return;
    enoteSendActionItemPatch(button, { due_unknown: true }, 'Đã đánh dấu việc chưa xác định hạn.');
}

function enoteClearActionItemAssignee(button) {
    const form = button.closest('.action-edit-form');
    if (!form) return;
    enoteSendActionItemPatch(button, { clear_assignee: true }, 'Đã bỏ người phụ trách.');
}

async function enoteToggleActionItem(box) {
    const id = box.dataset.actionId;
    const want = box.checked;
    const token = getToken();
    try {
        const resp = await fetch('/api/action-items/' + id, {
            method: 'PATCH',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': token ? 'Bearer ' + token : ''
            },
            body: JSON.stringify({ done: want })
        });
        if (!resp.ok) {
            box.checked = !want;
            showToast('Không cập nhật được trạng thái', 'error');
            return;
        }
        const row = box.closest('.action-row');
        if (row) row.classList.toggle('action-done', want);
    } catch (err) {
        box.checked = !want;
        showToast('Lỗi kết nối: ' + err.message, 'error');
    }
}

(function wirePauseButton() {
    const btn = document.getElementById('pause-btn');
    if (btn) btn.addEventListener('click', togglePauseRecording);
})();

stopBtn.onclick = async () => {
    if (isStopping) return;
    isStopping = true;
    isPaused = false;
    stopBtn.disabled = true;
    const pauseBtnStop = document.getElementById('pause-btn');
    if (pauseBtnStop) pauseBtnStop.classList.add('hidden');
    document.body.classList.remove('rec-paused');
    statusText.innerHTML = 'Kết nối: <span class="text-amber-500">Đang hoàn tất…</span>';
    if (enoteRecTimer) { clearInterval(enoteRecTimer); enoteRecTimer = null; }
    enoteRecStart = null;
    const recordingBlob = await stopLocalRecordingArchive();
    stopLocalAudio();
    const sentFinalization = sendFinalizationFrame();
    if (ws && ws.readyState === WebSocket.OPEN) {
        setTimeout(() => ws.close(), sentFinalization ? 750 : 0);
    }
    try {
        await uploadRealtimeRecording(recordingBlob);
        await idbBackupClear(window.currentMeetingId);
        showToast('Đã lưu bản ghi âm', 'success');
        if (window.currentMeetingId) {
            const token = getToken();
            await fetch(`/api/meetings/${window.currentMeetingId}`, {
                method: 'PUT',
                headers: {
                    'Content-Type': 'application/json',
                    'Authorization': token ? 'Bearer ' + token : ''
                },
                body: JSON.stringify({ status: 'completed', end_time: new Date().toISOString() })
            });
            // Nâng cấp chất lượng ngầm: re-ASR bản ghi gốc (batch full-context)
            // ghi đè transcript streaming. Fail thì im lặng — user vẫn có bản tạm.
            try {
                await fetch(`/api/meetings/${window.currentMeetingId}/retranscribe`, {
                    method: 'POST',
                    headers: { 'Authorization': token ? 'Bearer ' + token : '' }
                });
            } catch (_) { /* nâng cấp fail không chặn việc lưu */ }
        }
    } catch (err) {
        showToast(err.message || 'Không lưu được bản ghi âm', 'error');
    }
    setTimeout(() => {
        if (window.currentMeetingId) {
            mainArea.classList.remove('hidden');
            recorderArea.classList.add('hidden');
            // Detail page sẽ tự hiện banner "upgrading" nếu re-ASR đang chạy
            htmx.ajax('GET', `/api/meetings/${window.currentMeetingId}/detail`, { target: '#main-area' });
        } else {
            window.location.reload();
        }
    }, sentFinalization ? 1200 : 300);
};

// ── Realtime Notes ────────────────────────────────────────────
let enoteRecStart = null;
let enoteRecTimer = null;
const NOTE_DELAY_COMPENSATION = 8.0;

function enoteRealtimeFormat(seconds) {
    if (seconds < 0) seconds = 0;
    const total = Math.floor(seconds);
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    const pad = (n) => String(n).padStart(2, '0');
    return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

function enoteLineSeconds(beg) {
    const m = String(beg || '').split(':').map(Number);
    if (m.length < 2 || m.some(n => isNaN(n))) return null;
    return (m[0] * 3600 || 0) + (m[1] * 60 || 0) + (m[2] || 0);
}

function enoteRealtimeElapsed() {
    const now = isPaused ? pauseStartedAt : Date.now();
    return enoteRecStart === null ? 0 : Math.max(0, (now - enoteRecStart) / 1000);
}

function enoteRealtimeUpdateTimer() {
    const el = document.getElementById('realtime-note-timer');
    if (el) el.textContent = enoteRealtimeFormat(enoteRealtimeElapsed());
}

function enoteRealtimeAppendNote(note) {
    const list = document.getElementById('realtime-notes-list');
    if (!list) return;
    const empty = list.querySelector('.note-empty');
    if (empty) empty.remove();
    const div = document.createElement('div');
    div.className = 'note-item';
    div.id = 'note-item-' + note.id;
    const head = document.createElement('div');
    head.className = 'note-item-head';
    const timeBtn = document.createElement('button');
    timeBtn.type = 'button';
    timeBtn.className = 'note-time-btn';
    timeBtn.title = 'Nhảy tới chỗ đang nói gần mốc này';
    timeBtn.innerHTML = '<i aria-hidden=\"true\" class="fas fa-clock"></i> ' + enoteRealtimeFormat(note.timestamp);
    timeBtn.onclick = function() { enoteRealtimeSeekNote(note.timestamp); };
    const delBtn = document.createElement('button');
    delBtn.type = 'button';
    delBtn.className = 'btn-icon-sm';
    delBtn.title = 'Xóa ghi chú';
    delBtn.onclick = function() { enoteRealtimeDeleteNote(note.id); };
    delBtn.innerHTML = '<i aria-hidden=\"true\" class="fas fa-trash-can"></i>';
    head.appendChild(timeBtn);
    head.appendChild(delBtn);
    const content = document.createElement('p');
    content.className = 'note-item-content';
    content.textContent = note.content || '';
    div.appendChild(head);
    div.appendChild(content);
    list.appendChild(div);
    list.scrollTop = list.scrollHeight;
}

async function enoteRealtimeAddNote() {
    const input = document.getElementById('realtime-note-input');
    const content = (input && input.value ? input.value : '').trim();
    if (!content) { showToast('Nhập nội dung ghi chú', 'warning'); return; }
    if (!window.currentMeetingId) { showToast('Chưa có cuộc họp đang ghi', 'error'); return; }
    const timestamp = Math.max(0, enoteRealtimeElapsed() - NOTE_DELAY_COMPENSATION);
    const token = getToken();
    try {
        const resp = await fetch('/api/meetings/' + window.currentMeetingId + '/notes', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': token ? 'Bearer ' + token : ''
            },
            body: JSON.stringify({ timestamp: timestamp, content: content })
        });
        const data = await resp.json();
        if (!resp.ok) {
            showToast(data.error || 'Không thể thêm ghi chú', 'error');
            return;
        }
        if (input) input.value = '';
        enoteRealtimeAppendNote(data);
        showToast('Đã thêm ghi chú', 'success');
    } catch (err) {
        showToast('Lỗi kết nối: ' + err.message, 'error');
    }
}

async function enoteRealtimeDeleteNote(noteId) {
    const ok = await confirmDialog('Xóa ghi chú này?', { confirmText: 'Xóa' });
    if (!ok) return;
    const token = getToken();
    try {
        const resp = await fetch('/api/notes/' + noteId, {
            method: 'DELETE',
            headers: { 'Authorization': token ? 'Bearer ' + token : '' }
        });
        if (!resp.ok) {
            showToast('Không thể xóa ghi chú', 'error');
            return;
        }
        const el = document.getElementById('note-item-' + noteId);
        if (el) el.remove();
        showToast('Đã xóa ghi chú', 'success');
    } catch (err) {
        showToast('Lỗi kết nối: ' + err.message, 'error');
    }
}

async function enoteRealtimeLoadNotes() {
    const list = document.getElementById('realtime-notes-list');
    if (!list || !window.currentMeetingId) return;
    const token = getToken();
    try {
        const resp = await fetch('/api/meetings/' + window.currentMeetingId + '/notes', {
            headers: { 'Authorization': token ? 'Bearer ' + token : '' }
        });
        const data = await resp.json();
        if (!resp.ok || !data.notes) return;
        list.innerHTML = '';
        if (!data.notes.length) {
            list.innerHTML = '<p class="text-xs text-dim note-empty">Chưa có ghi chú.</p>';
            return;
        }
        data.notes.forEach(note => enoteRealtimeAppendNote(note));
    } catch (err) { /* ignore load errors */ }
}

function enoteRealtimeSeekNote(seconds) {
    const target = document.querySelector('#transcript-output [data-ts]');
    if (!target) { showToast('Chưa có nội dung transcript để nhảy tới', 'error'); return; }
    let best = null;
    let bestTs = -Infinity;
    document.querySelectorAll('#transcript-output [data-ts]').forEach(el => {
        const ts = parseInt(el.dataset.ts, 10);
        if (ts <= seconds && ts > bestTs) { bestTs = ts; best = el; }
    });
    if (!best) { showToast('Không tìm thấy dòng tương ứng', 'error'); return; }
    best.scrollIntoView({ behavior: 'smooth', block: 'start' });
    best.classList.add('note-seek-target');
    setTimeout(() => best.classList.remove('note-seek-target'), 1800);
}

(function wireRealtimeNotes() {
    const addBtn = document.getElementById('realtime-note-add');
    if (addBtn) addBtn.addEventListener('click', enoteRealtimeAddNote);
    const input = document.getElementById('realtime-note-input');
    if (input) {
        input.addEventListener('keydown', (e) => {
            if (isImeKeyEvent(e)) return;  // Enter để chốt dấu, không phải để gửi ghi chú
            if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                enoteRealtimeAddNote();
            }
        });
    }
})();

// ── Viewer mode: ?watch=<meetingId> — chỉ xem, không mic/control ──
let viewerWs = null;
let viewerReconnectAttempts = 0;

function viewerAppendTranscriptLine(line) {
    if (!line || !line.text || !line.text.trim()) return;
    const hint = transcriptOutput.querySelector('.transcript-hint');
    if (hint) hint.remove();
    const row = tsBubbleEl(line.speaker || '--', line.text, line.beg, false);
    transcriptOutput.appendChild(row);
    // Viewer luôn auto-scroll (không tương tác cuộn nhiều)
    transcriptOutput.scrollTop = transcriptOutput.scrollHeight;
}

function connectViewerWebSocket(meetingId, token) {
    const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    viewerWs = new WebSocket(`${protocol}//${window.location.host}/api/ws/watch?meeting_id=${meetingId}&token=${encodeURIComponent(token)}`);
    viewerWs.onmessage = (e) => {
        let data;
        try { data = JSON.parse(e.data); } catch (_) { return; }
        if (data.type === 'error') { showToast(data.error || 'Lỗi', 'error'); return; }
        if (data.type === 'room_joined') { showToast('Đã vào phòng xem trực tiếp', 'success'); return; }
        if (data.type === 'speaker_changed') {
            markActiveAttendee(data.speaker);
            return;
        }
        if (data.type === 'turn_summary') { appendTurnSummary(data.speaker, data.summary, data.turn_id); return; }
        if (data.type === 'secretary_insight') { appendSecretaryInsight(data.kind, data.text); return; }
        if (Array.isArray(data.lines)) data.lines.forEach(viewerAppendTranscriptLine);
    };
    viewerWs.onclose = () => {
        // Host kết thúc phiên thì thôi thử lại; ngắt mạng thì backoff
        setTimeout(() => {
            if (!isStopping && viewerReconnectAttempts < 6) {
                viewerReconnectAttempts++;
                connectViewerWebSocket(meetingId, token);
            }
        }, Math.min(1000 * 2 ** viewerReconnectAttempts, 10000));
    };
}

(function initViewerMode() {
    const params = new URLSearchParams(window.location.search);
    const watchId = parseInt(params.get('watch'), 10);
    const urlToken = params.get('token') || getToken();
    if (!watchId) return;

    window.currentMeetingId = watchId;
    if (urlToken) localStorage.setItem(TOKEN_KEY, urlToken);
    const token = getToken();
    if (!token) {
        showToast('Cần đăng nhập để xem cuộc họp', 'error');
        return;
    }

    document.addEventListener('DOMContentLoaded', () => {
        mainArea.classList.add('hidden');
        recorderArea.classList.remove('hidden');
        stopBtn.classList.add('hidden');
        if (inviteViewBtn) inviteViewBtn.classList.add('hidden');
        statusText.innerHTML = 'Chế độ: <span class="text-primary fw-700">Xem trực tiếp</span>';

        // Roster chips: highlight-only
        document.querySelectorAll('.attendee-chip').forEach(chip => {
            chip.disabled = true;
            chip.style.cursor = 'default';
        });

        fetch(`/api/meetings/${watchId}`, {
            headers: { 'Authorization': 'Bearer ' + token }
        }).then(r => r.ok ? r.json() : Promise.reject(new Error('Không truy cập được cuộc họp')))
          .then(meeting => {
              document.getElementById('mode-title').textContent = meeting.title || `Cuộc họp #${watchId}`;
              // Roster qua endpoint riêng (GET /meetings/:id không trả attendees)
              return fetch(`/api/meetings/${watchId}/attendees`, {
                  headers: { 'Authorization': 'Bearer ' + token }
              }).then(r => r.ok ? r.json() : []).then(list => {
                  window.currentAttendees = (list || []).map(a => ({ name: a.display_name, id: a.user_id || 0 }));
                  renderSpeakerRoster();
                  document.querySelectorAll('.attendee-chip').forEach(chip => {
                      chip.disabled = true;
                      chip.style.cursor = 'default';
                      chip.onclick = null;
                  });
              });
          })
          .catch(err => showToast(err.message, 'error'));

        // Transcript cũ trước khi nhận live
        fetch(`/api/transcription/${watchId}`, {
            headers: { 'Authorization': 'Bearer ' + token }
        }).then(r => r.ok ? r.json() : { segments: [] })
          .then(t => {
              (t.segments || []).forEach(seg => viewerAppendTranscriptLine(seg));
              if ((t.segments || []).length) transcriptOutput.scrollTop = transcriptOutput.scrollHeight;
          });

        connectViewerWebSocket(watchId, token);
    });
})();

// ── Giọng mẫu (Cài đặt): ghi âm trực tiếp hoặc tải tệp ghi âm ──────────────
// Ghi bằng MediaRecorder → gửi multipart tới /api/speakers/enroll-sample.
// Không cần đổi hộp thoại chọn tệp: tệp ghi âm được đưa thẳng vào FormData.
let voiceSampleRecorder = null;
let voiceSampleChunks = [];
let voiceSampleBlob = null;
let voiceSampleTimer = null;
let voiceSampleStartedAt = 0;

function voiceSampleSeconds() {
    return voiceSampleStartedAt ? Math.max(0, (Date.now() - voiceSampleStartedAt) / 1000) : 0;
}

function voiceSampleSetStatus(text) {
    const el = document.getElementById('voiceprint-status');
    if (el) el.textContent = text || '';
}

async function voiceSampleToggleRecording() {
    const btn = document.getElementById('voiceprint-record');
    if (voiceSampleRecorder && voiceSampleRecorder.state === 'recording') {
        voiceSampleRecorder.stop();
        return;
    }
    voiceSampleSetStatus('');
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
        // Ghi âm trực tiếp chỉ chạy ở "ngữ cảnh bảo mật" (HTTPS hoặc localhost).
        // Mở giao diện bằng http://<ip> sẽ bị trình duyệt chặn micro hoàn toàn.
        voiceSampleSetStatus('Trình duyệt chặn micro ở địa chỉ HTTP không bảo mật — hãy mở giao diện bằng HTTPS (cổng 8443) rồi thử lại.');
        return;
    }
    try {
        const stream = await navigator.mediaDevices.getUserMedia({
            audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true },
        });
        voiceSampleChunks = [];
        voiceSampleBlob = null;
        const preferred = 'audio/webm;codecs=opus';
        voiceSampleRecorder = MediaRecorder.isTypeSupported(preferred)
            ? new MediaRecorder(stream, { mimeType: preferred })
            : new MediaRecorder(stream);
        voiceSampleRecorder.ondataavailable = (e) => {
            if (e.data && e.data.size) voiceSampleChunks.push(e.data);
        };
        voiceSampleRecorder.onstop = () => {
            stream.getTracks().forEach((track) => track.stop());
            clearTimeout(voiceSampleTimer);
            voiceSampleBlob = new Blob(voiceSampleChunks, { type: 'audio/webm' });
            voiceSampleSetStatus('Đã ghi ' + voiceSampleSeconds().toFixed(1) + ' giây — bấm "Lưu giọng mẫu" để đăng ký.');
            if (btn) {
                btn.classList.remove('recording');
                btn.innerHTML = '<i aria-hidden="true" class="fas fa-microphone"></i> Ghi âm trực tiếp';
            }
        };
        voiceSampleStartedAt = Date.now();
        voiceSampleRecorder.start();
        // Trần 20 giây: mẫu dài hơn không cần thiết và dễ lẫn tiếng người khác.
        voiceSampleTimer = setTimeout(() => {
            if (voiceSampleRecorder && voiceSampleRecorder.state === 'recording') voiceSampleRecorder.stop();
        }, 20000);
        if (btn) {
            btn.classList.add('recording');
            btn.innerHTML = '<i aria-hidden="true" class="fas fa-stop"></i> Dừng ghi';
        }
        voiceSampleSetStatus('Đang ghi âm… nói liên tục 3–20 giây, một người.');
    } catch (err) {
        voiceSampleSetStatus('Không mở được micro: ' + (err && err.message ? err.message : err));
    }
}

async function voiceSampleSave() {
    const nameEl = document.getElementById('voiceprint-name');
    const fileEl = document.getElementById('voiceprint-file');
    const resultEl = document.getElementById('voiceprint-result');
    const name = nameEl ? nameEl.value.trim() : '';
    if (!name) {
        showToast('Nhập tên người trước khi lưu', 'error');
        return;
    }
    const file = (fileEl && fileEl.files && fileEl.files[0]) || voiceSampleBlob;
    if (!file) {
        showToast('Chọn tệp ghi âm hoặc ghi âm trực tiếp trước', 'error');
        return;
    }

    const fd = new FormData();
    fd.append('name', name);
    fd.append('file', file, file.name || 'ghi-am.webm');
    voiceSampleSetStatus('Đang trích đặc trưng giọng… (có thể mất 5–15 giây)');
    if (resultEl) resultEl.innerHTML = '';
    try {
        const resp = await fetch('/api/speakers/enroll-sample', {
            method: 'POST',
            headers: { 'Authorization': 'Bearer ' + getToken() },
            body: fd,
        });
        if (resp.status === 401) {
            handleUnauthorized();
            return;
        }
        const html = await resp.text();
        if (resultEl) resultEl.innerHTML = html;
        if (resp.ok) {
            showToast('Đã lưu giọng mẫu cho ' + name, 'success');
            voiceSampleBlob = null;
            if (fileEl) fileEl.value = '';
            if (nameEl) nameEl.value = '';
            voiceSampleSetStatus('');
            if (window.htmx) htmx.ajax('GET', '/api/speakers', { target: '#voiceprint-list', swap: 'innerHTML' });
        } else {
            voiceSampleSetStatus('');
        }
    } catch (err) {
        voiceSampleSetStatus('');
        if (resultEl) resultEl.innerHTML = '<div class="alert-error">Không gửi được yêu cầu: ' + err + '</div>';
    }
}

document.addEventListener('click', (e) => {
    const target = e.target;
    if (!target || !target.closest) return;
    if (target.closest('#voiceprint-record')) voiceSampleToggleRecording();
    else if (target.closest('#voiceprint-save')) voiceSampleSave();
});


/* ── Phản hồi tức thì + tooltip có kiểm soát (07/11) ───────────────────────────
   Vì sao làm: (1) bấm nút chậm (Xuất Word, Nâng cấp chất lượng, xoá…) thì nút KHÔNG
   đổi gì cho tới khi máy chủ trả lời — người dùng tưởng không ăn và bấm lại lần hai.
   (2) Hơn 40 nút chỉ có biểu tượng dựa vào `title` của trình duyệt: trễ ~1 giây,
   không style được, không hiện trên thiết bị cảm ứng.
   Đo được sau khi làm: thời gian từ cú bấm tới phản hồi đầu tiên; số nút `title`. */
(function () {
    'use strict';

    /* 1. Trạng thái đang xử lý — gắn vào CHÍNH phần tử phát request. */
    // Một biểu mẫu gửi bằng nút: trạng thái đang xử lý phải nằm trên NÚT, không phải trên
    // <form>. Trước đây `hx-post` trên biểu mẫu ⇒ gắn cờ vào form, còn trình nghe `submit`
    // lại gắn vào nút và chỉ được gỡ bởi hẹn 20 giây ⇒ sau khi dịch xong, nút "Dịch ngay"
    // vẫn `disabled` (đo được: disabled=true, aria-busy="true" sau 9 giây).
    function hostOf(el) {
        if (!el || el.nodeType !== 1) return el;
        if (el.tagName === 'FORM') {
            var btn = el.querySelector('[type="submit"]') || el.querySelector('button');
            if (btn) return btn;
        }
        if (!el.closest) return el;
        return el.closest('button, a, [role="button"]') || el;
    }
    function markBusy(el) {
        el = hostOf(el);
        if (!el || el.nodeType !== 1 || el.hasAttribute('data-busy')) return;
        el.setAttribute('data-busy', '1');
        el.setAttribute('aria-busy', 'true');
        el.classList.add('is-busy');
        if (el.tagName === 'BUTTON') {
            el.dataset.wasEnabled = el.disabled ? '0' : '1';
            el.disabled = true;
        }
    }
    function clearBusy(el) {
        el = hostOf(el);
        if (!el || el.nodeType !== 1 || !el.hasAttribute('data-busy')) return;
        el.removeAttribute('data-busy');
        el.removeAttribute('aria-busy');
        el.classList.remove('is-busy');
        if (el.tagName === 'BUTTON' && el.dataset.wasEnabled === '1') el.disabled = false;
        delete el.dataset.wasEnabled;
    }
    document.addEventListener('htmx:beforeRequest', function (e) {
        markBusy(e.detail && e.detail.elt);
    });
    ['htmx:afterRequest', 'htmx:responseError', 'htmx:sendError', 'htmx:timeout', 'htmx:abort']
        .forEach(function (name) {
            document.addEventListener(name, function (e) { clearBusy(e.detail && e.detail.elt); });
        });
    // Biểu mẫu không đi qua htmx (đăng nhập, lưu cấu hình): gắn ngay khi submit.
    document.addEventListener('submit', function (e) {
        var btn = e.target && e.target.querySelector ? e.target.querySelector('[type="submit"]') : null;
        if (!btn) return;
        markBusy(btn);
        setTimeout(function () { clearBusy(btn); }, 20000);
    }, true);

    /* 2. Tooltip: thay `title` của trình duyệt bằng hộp có kiểm soát. */
    var tip = null, tipTimer = null, tipTarget = null, DELAY = 400;
    function ensureTip() {
        if (tip && tip.isConnected) return tip;
        tip = document.createElement('div');
        tip.className = 'tip';
        tip.setAttribute('role', 'tooltip');
        tip.hidden = true;
        document.body.appendChild(tip);
        return tip;
    }
    function labelOf(el) {
        return ((el.getAttribute('data-tip') || el.getAttribute('title') || '') + '').trim();
    }
    function hideTip() {
        clearTimeout(tipTimer);
        tipTimer = null;
        if (tipTarget && tipTarget.dataset.tipTitle !== undefined) {
            tipTarget.setAttribute('title', tipTarget.dataset.tipTitle);
            delete tipTarget.dataset.tipTitle;
        }
        if (tipTarget) tipTarget.removeAttribute('data-tip-shown');
        tipTarget = null;
        if (tip) tip.hidden = true;
    }
    function showTip(el) {
        var text = labelOf(el);
        if (!text) return;
        var node = ensureTip();
        node.textContent = text;
        node.hidden = false;
        if (el.hasAttribute('title')) {
            el.dataset.tipTitle = el.getAttribute('title');
            el.removeAttribute('title');
        }
        el.setAttribute('data-tip-shown', '1');
        var r = el.getBoundingClientRect();
        var n = node.getBoundingClientRect();
        var top = r.top - n.height - 8;
        if (top < 4) top = r.bottom + 8;
        var left = r.left + r.width / 2 - n.width / 2;
        left = Math.min(Math.max(8, left), window.innerWidth - n.width - 8);
        node.style.top = Math.round(top) + 'px';
        node.style.left = Math.round(left) + 'px';
    }
    // Đánh dấu riêng: khi đang hiện tooltip, `title` đã bị gỡ nên KHÔNG thể dùng lại
    // selector `[title]` để tìm phần tử (đã vấp: tooltip không ẩn, title không trả lại).
    function targetOf(node) {
        return node && node.closest ? node.closest('[title], [data-tip], [data-tip-shown]') : null;
    }
    document.addEventListener('pointerover', function (e) {
        var el = targetOf(e.target);
        if (!el || el === tipTarget || (el.closest && el.closest('.tip, .toast'))) return;
        clearTimeout(tipTimer);
        tipTarget = el;
        tipTimer = setTimeout(function () { showTip(el); }, DELAY);
    });
    document.addEventListener('pointerout', function (e) {
        var el = targetOf(e.target);
        if (el && el === tipTarget) hideTip();
    });
    // Bàn phím: hiện NGAY khi tiêu điểm vào, không chờ 400 ms.
    document.addEventListener('focusin', function (e) {
        var el = targetOf(e.target);
        if (!el) return;
        clearTimeout(tipTimer);
        tipTarget = el;
        showTip(el);
    });
    document.addEventListener('focusout', hideTip);
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape') hideTip(); });
    document.addEventListener('scroll', hideTip, true);
    window.addEventListener('resize', hideTip);
})();

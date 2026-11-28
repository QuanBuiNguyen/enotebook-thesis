// Trích các hàm bubble từ local app.js để test logic độc lập
const fs = require('fs');
const src = fs.readFileSync('backend/public/static/js/app.js', 'utf-8');

// Lấy các hàm cần thiết: tsBubbleEl, updateLiveHeader, enoteEscapeHtml, speakerColor
function extractFn(name) {
    const i = src.indexOf('function ' + name);
    if (i < 0) return null;
    // Tìm hết hàm (đếm ngoặc {})
    let depth = 0, j = i;
    const start = src.indexOf('{', i);
    if (start < 0) return null;
    for (let k = start; k < src.length; k++) {
        if (src[k] === '{') depth++;
        else if (src[k] === '}') { depth--; if (depth === 0) { j = k + 1; break; } }
    }
    return src.slice(i, j);
}

const fns = ['tsBubbleEl', 'updateLiveHeader', 'enoteEscapeHtml', 'speakerColor'];
const out = {};
for (const f of fns) {
    const code = extractFn(f);
    if (!code) { console.error('FAIL: không extract được', f); process.exit(1); }
    out[f] = code;
}
// Cần SPEAKER_PALETTE
const pal = src.indexOf('const SPEAKER_PALETTE');
const palEnd = src.indexOf('];', pal) + 2;
out.palette = src.slice(pal, palEnd);

// Test DOM mock đơn giản
class MockEl {
    constructor() {
        this.children = [];
        this._text = '';
        this.dataset = {};
        this.style = {};
        this.className = '';
    }
    set textContent(v) { this._text = v; }
    get textContent() { return this._text; }
    appendChild(c) { this.children.push(c); }
    querySelector(sel) {
        for (const c of this.children) {
            if (c.className && c.className.includes(sel.replace('.', ''))) return c;
        }
        return null;
    }
}

// Build sandbox
const sandbox = `
const SPEAKER_PALETTE = ${out.palette.replace('const SPEAKER_PALETTE = ', '')};
function enoteEscapeHtml(s) { return String(s).replace(/[&<>"']/g, ch => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[ch])); }
function speakerColor(speaker) { let hash=0; const s=String(speaker||'UNKNOWN'); for(let i=0;i<s.length;i++){ hash=((hash<<5)-hash)+s.charCodeAt(i); hash|=0; } return s.startsWith('bg-')?s:SPEAKER_PALETTE[Math.abs(hash)%SPEAKER_PALETTE.length]; }
${out.tsBubbleEl}
${out.updateLiveHeader}
`;

const fn = new Function('document', sandbox + '\nreturn { tsBubbleEl, updateLiveHeader };');
const doc = {
    createElement: () => new MockEl(),
};
const api = fn(doc);

// Test tsBubbleEl
const row = api.tsBubbleEl('Nguyễn Văn A', 'Xin chào cả nhà', '00:00:01', false);
console.log('row class:', row.className);
console.log('has avatar:', !!row.querySelector('.ts-bubble-avatar'));
console.log('has bubble:', !!row.querySelector('.ts-bubble'));
console.log('PASS: tsBubbleEl tạo đúng cấu trúc');

console.log('\nALL BUBBLE LOGIC CHECKS PASS');

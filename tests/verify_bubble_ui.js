// Verify app.js syntax + bubble render logic (headless Node)
const fs = require('fs');
const path = require('path');

const src = fs.readFileSync(path.join('backend/public/static/js/app.js'), 'utf-8');

// 1. Syntax check
try {
    new Function(src);
    console.log('PASS: app.js syntax OK');
} catch (e) {
    console.error('FAIL: syntax error:', e.message);
    process.exit(1);
}

// 2. Các hàm bubble/autoscroll tồn tại
const checks = [
    ['tsBubbleEl', 'function tsBubbleEl'],
    ['updateLiveHeader', 'function updateLiveHeader'],
    ['maybeAutoScroll', 'function maybeAutoScroll'],
    ['autoScrollEnabled', 'let autoScrollEnabled'],
    ['liveHeaderEl', 'let liveHeaderEl'],
];
for (const [name, sig] of checks) {
    if (!src.includes(sig)) {
        console.error(`FAIL: thiếu ${name} (${sig})`);
        process.exit(1);
    }
    console.log(`PASS: ${name} present`);
}

// 3. Viewer dùng bubble
if (!src.includes('viewerAppendTranscriptLine(line)')) {
    console.error('FAIL: viewerAppendTranscriptLine thiếu');
    process.exit(1);
}

// 4. Reset khi startRecording
if (!src.includes('liveHeaderEl = null;') || !src.includes('autoScrollEnabled = true;')) {
    console.error('FAIL: thiếu reset state khi startRecording');
    process.exit(1);
}

console.log('\nALL JS CHECKS PASS');

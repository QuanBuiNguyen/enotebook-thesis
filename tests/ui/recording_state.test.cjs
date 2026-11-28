const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync('backend/public/static/js/app.js', 'utf8');
function section(start, end) { return source.slice(source.indexOf(start), source.indexOf(end, source.indexOf(start))); }

test('elapsed freezes during pause and remains aligned on resume', () => {
 const ctx = vm.createContext({enoteRecStart:1000,isPaused:true,pauseStartedAt:6000,Date:{now:()=>16000}});
 vm.runInContext(section('function enoteRealtimeElapsed()', 'function enoteRealtimeUpdateTimer()'),ctx);
 assert.equal(ctx.enoteRealtimeElapsed(),5);
 ctx.isPaused=false;ctx.enoteRecStart=11000;
 assert.equal(ctx.enoteRealtimeElapsed(),5);
});

test('failed recovery retains backup and never recursively starts another scan',async()=>{
 let scans=0, clears=0;
 const ctx=vm.createContext({Blob,window:{currentMeetingId:42},uploadRealtimeRecording:async()=>{throw Error('offline')},idbBackupClear:async()=>{clears++},showToast:()=>{},idbScanBackups:()=>{scans++}});
 vm.runInContext(section('async function idbRecoverBackup(', 'async function idbScanBackups('),ctx);
 await ctx.idbRecoverBackup(1,[{blob:new Blob(['audio'])}]);
 assert.equal(clears,0);assert.equal(scans,0);assert.equal(ctx.window.currentMeetingId,42);
});

test('archive uses its original meeting and drains pending backup before stop resolves',async()=>{
 let recorder, finishWrite;
 const writes=[];
 class Recorder {
  constructor(){recorder=this;this.state='recording';this.mimeType='audio/webm'}
  start(){}
  stop(){this.onstop()}
 }
 const ctx=vm.createContext({Blob,Promise,window:{currentMeetingId:10,MediaRecorder:Recorder},MediaRecorder:Recorder,recordingChunks:[],mediaRecorder:null,pickRecordingMimeType:()=>'',showToast:()=>{},idbBackupClear:async()=>{},idbBackupPut:(id)=>{writes.push(id);return new Promise(r=>{finishWrite=r})}});
 vm.runInContext(section('function startLocalRecordingArchive(', 'async function uploadRealtimeRecording('),ctx);
 ctx.startLocalRecordingArchive({});ctx.window.currentMeetingId=20;
 recorder.ondataavailable({data:new Blob(['audio'])});
 let stopped=false;const stop=ctx.stopLocalRecordingArchive().then(()=>{stopped=true});
 await new Promise(r=>setImmediate(r));
 assert.deepEqual(writes,[10]);assert.equal(stopped,false);
 finishWrite();await stop;assert.equal(stopped,true);
});

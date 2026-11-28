/**
 * AudioWorklet Processor for Cohere Transcribe
 * Replaces deprecated ScriptProcessorNode
 */

class AudioCaptureProcessor extends AudioWorkletProcessor {
    constructor() {
        super();
        this.isRecording = false;
        this.contextSampleRate = 16000;
        this.phase = 0; // fractional offset of next output sample within current buffer

        this.port.onmessage = (event) => {
            const d = event.data;
            if (!d) return;
            if (d.type === 'start') {
                this.isRecording = true;
            } else if (d.type === 'stop') {
                this.isRecording = false;
            } else if (d.type === 'config') {
                this.contextSampleRate = d.contextSampleRate || 16000;
            }
        };
    }

    _resampleTo16k(input) {
        const ratio = this.contextSampleRate / 16000;
        if (ratio <= 1.001) {
            return Float32Array.from(input);
        }
        const out = [];
        let i = this.phase;
        while (i < input.length) {
            const idx = Math.floor(i);
            const frac = i - idx;
            const i0 = Math.min(idx, input.length - 1);
            const i1 = Math.min(idx + 1, input.length - 1);
            out.push(input[i0] + (input[i1] - input[i0]) * frac);
            i += ratio;
        }
        this.phase = i - input.length;
        return Float32Array.from(out);
    }

    process(inputs, outputs, parameters) {
        if (!this.isRecording || inputs.length === 0 || inputs[0].length === 0) {
            return true;
        }

        const channels = inputs[0];
        let input;
        if (channels.length === 1) {
            input = channels[0];
        } else {
            // Downmix to mono: average all channels (Chrome may deliver stereo
            // even when channelCount:1 is requested, and audio may sit on the
            // right channel only -> reading inputs[0][0] alone yields silence).
            const n = channels[0].length;
            input = new Float32Array(n);
            for (let c = 0; c < channels.length; c++) {
                const ch = channels[c];
                for (let i = 0; i < n; i++) input[i] += ch[i];
            }
            for (let i = 0; i < n; i++) input[i] /= channels.length;
        }

        if (input) {
            const data = this._resampleTo16k(input);
            if (data.length > 0) {
                this.port.postMessage({
                    type: 'audio',
                    data,
                    channels: channels.length
                }, [data.buffer]);
            }
        }

        return true;
    }
}

registerProcessor('audio-capture-processor', AudioCaptureProcessor);

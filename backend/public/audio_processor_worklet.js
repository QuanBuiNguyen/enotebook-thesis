/**
 * AudioWorklet Processor for Cohere Transcribe
 * Replaces deprecated ScriptProcessorNode
 */

class AudioCaptureProcessor extends AudioWorkletProcessor {
    constructor() {
        super();
        this.isRecording = false;
        
        this.port.onmessage = (event) => {
            if (event.data.type === 'start') {
                this.isRecording = true;
            } else if (event.data.type === 'stop') {
                this.isRecording = false;
            }
        };
    }

    process(inputs, outputs, parameters) {
        if (!this.isRecording || inputs.length === 0 || inputs[0].length === 0) {
            return true;
        }

        const channels = inputs[0];
        let data;
        if (channels.length === 1) {
            data = channels[0];
        } else {
            // Downmix to mono: average all channels (Chrome may deliver stereo
            // even when channelCount:1 is requested, and audio may sit on the
            // right channel only -> reading inputs[0][0] alone yields silence).
            const n = channels[0].length;
            data = new Float32Array(n);
            for (let c = 0; c < channels.length; c++) {
                const ch = channels[c];
                for (let i = 0; i < n; i++) data[i] += ch[i];
            }
            for (let i = 0; i < n; i++) data[i] /= channels.length;
        }

        if (data) {
            this.port.postMessage({
                type: 'audio',
                data,
                channels: channels.length
            }, [data.buffer]);
        }

        return true;
    }
}

registerProcessor('audio-capture-processor', AudioCaptureProcessor);

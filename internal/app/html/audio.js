(() => {
  const root = document.querySelector('[data-audio-recorder]');
  if (!root || !window.MediaRecorder || !navigator.mediaDevices?.getUserMedia) return;
  const get = name => root.querySelector('[data-audio-' + name + ']');
  const start = get('start'), stop = get('stop'), preview = get('preview');
  const save = get('save'), discard = get('discard'), actions = get('save-actions');
  const status = get('status');
  const limit = 10 * 1024 * 1024;
  let recorder, stream, recording, objectURL, timer;
  let chunks = [], size = 0, failed = false;
  const release = () => {
    clearTimeout(timer);
    if (stream) stream.getTracks().forEach(track => track.stop());
    stream = null;
  };
  const reset = () => {
    if (objectURL) URL.revokeObjectURL(objectURL);
    objectURL = null;
    recording = null;
    preview.removeAttribute('src');
    preview.load();
    preview.hidden = true;
    actions.hidden = true;
    start.hidden = false;
    start.disabled = false;
    stop.hidden = true;
  };
  root.hidden = false;
  start.onclick = async () => {
    start.disabled = true;
    status.textContent = 'Waiting for microphone permission…';
    try {
      stream = await navigator.mediaDevices.getUserMedia({audio: true});
      const formats = ['audio/webm;codecs=opus', 'audio/ogg;codecs=opus', 'audio/mp4'];
      const mimeType = formats.find(type => MediaRecorder.isTypeSupported(type));
      recorder = new MediaRecorder(stream, mimeType ? {mimeType, audioBitsPerSecond: 48000} : {audioBitsPerSecond: 48000});
      chunks = []; size = 0; failed = false;
      recorder.ondataavailable = e => {
        size += e.data.size;
        if (size > limit) {
          failed = true;
          if (recorder.state !== 'inactive') recorder.stop();
        } else if (e.data.size) chunks.push(e.data);
      };
      recorder.onerror = () => {
        failed = true;
        if (recorder.state !== 'inactive') recorder.stop();
        release();
        reset();
        status.textContent = 'Recording failed. Try recording again or uploading an audio file.';
      };
      recorder.onstop = () => {
        release();
        stop.hidden = true;
        if (failed || !size) {
          reset();
          status.textContent = failed && size > limit ? 'Recording exceeded 10 MB. Try a shorter recording.' : 'No recording was captured. Try again.';
          return;
        }
        recording = new Blob(chunks, {type: recorder.mimeType});
        chunks = [];
        objectURL = URL.createObjectURL(recording);
        preview.src = objectURL;
        preview.hidden = false;
        actions.hidden = false;
        status.textContent = 'Listen before saving. Your recording has not been uploaded.';
      };
      recorder.start(1000);
      start.hidden = true;
      stop.hidden = false;
      status.textContent = 'Recording…';
      timer = setTimeout(() => {
        if (recorder.state !== 'inactive') recorder.stop();
      }, 5 * 60 * 1000);
    } catch (error) {
      release();
      reset();
      status.textContent = 'Could not access your microphone. Check permission or upload an audio file.';
    }
  };
  stop.onclick = () => {
    if (recorder?.state === 'recording') recorder.stop();
  };
  discard.onclick = () => {
    reset();
    status.textContent = 'Recording discarded.';
  };
  save.onclick = async () => {
    if (!recording) return;
    save.disabled = discard.disabled = true;
    status.textContent = 'Saving recording…';
    const ext = recording.type.includes('mp4') ? 'm4a' : recording.type.includes('ogg') ? 'ogg' : 'webm';
    const form = new FormData();
    form.append('action', 'upload');
    form.append('name', get('name').value.trim() || 'Voice note');
    form.append('file', recording, 'voice-note.' + ext);
    const csrf = document.querySelector('form[action="/audio"] input[name="_csrf"]').value;
    try {
      const response = await fetch('/audio', {method: 'POST', headers: {'Accept': 'application/json', 'X-CSRF-Token': csrf}, body: form});
      const data = await response.json();
      if (!response.ok || !data.success) throw new Error();
      reset();
      location.reload();
    } catch {
      status.textContent = 'Could not save your recording. You can try again without recording it again.';
      save.disabled = discard.disabled = false;
    }
  };
  window.addEventListener('pagehide', release);
})();

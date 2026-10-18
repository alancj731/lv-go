'use client';

import { type RefObject, useCallback, useEffect, useRef, useState } from 'react';

interface SpeechRecognitionAlternativeLike {
  transcript: string;
}

interface SpeechRecognitionResultLike {
  readonly isFinal: boolean;
  readonly length: number;
  readonly [index: number]: SpeechRecognitionAlternativeLike;
}

interface SpeechRecognitionResultListLike {
  readonly length: number;
  readonly [index: number]: SpeechRecognitionResultLike;
}

interface SpeechRecognitionEventLike extends Event {
  readonly resultIndex: number;
  readonly results: SpeechRecognitionResultListLike;
}

interface SpeechRecognitionErrorEventLike extends Event {
  readonly error: string;
}

interface SpeechRecognitionLike {
  continuous: boolean;
  interimResults: boolean;
  lang: string;
  onstart: (() => void) | null;
  onresult: ((event: SpeechRecognitionEventLike) => void) | null;
  onerror: ((event: SpeechRecognitionErrorEventLike) => void) | null;
  onend: (() => void) | null;
  start(): void;
  stop(): void;
  abort(): void;
}

interface SpeechRecognitionConstructorLike {
  new(): SpeechRecognitionLike;
}

declare global {
  interface Window {
    SpeechRecognition?: SpeechRecognitionConstructorLike;
    webkitSpeechRecognition?: SpeechRecognitionConstructorLike;
  }
}

type DictationStatus = 'idle' | 'requesting-permission' | 'starting' | 'listening' | 'stopping';
type MessageTone = 'quiet' | 'error' | 'success';

const DEFAULT_MESSAGE = 'Hold the microphone button while speaking. Recognition may use your browser’s online speech service.';

function errorMessage(error: string) {
  switch (error) {
    case 'not-allowed':
    case 'service-not-allowed':
      return 'Microphone access was denied. Allow it in your browser settings, then try again.';
    case 'audio-capture':
      return 'No working microphone was found. Check your device and browser settings.';
    case 'network':
      return 'Speech recognition could not reach the browser service. Check your connection and try again.';
    case 'language-not-supported':
    case 'language-unavailable':
      return 'The selected English locale is not available for speech recognition on this device.';
    case 'no-speech':
      return 'No speech was detected. Hold the button and try again.';
    default:
      return 'Voice input stopped unexpectedly. Hold the button and try again.';
  }
}

function mediaPermissionError(reason: unknown) {
  if (reason instanceof DOMException && (reason.name === 'NotAllowedError' || reason.name === 'SecurityError')) {
    return 'Microphone access was denied. Allow it in your browser settings, then try again.';
  }
  if (reason instanceof DOMException && reason.name === 'NotFoundError') {
    return 'No working microphone was found. Check your device and browser settings.';
  }
  return 'Microphone access could not be prepared. Check your browser settings and try again.';
}

export function useSpeechDictation({
  language,
  textareaRef,
  value,
  onChange,
}: {
  language: string;
  textareaRef: RefObject<HTMLTextAreaElement | null>;
  value: string;
  onChange: (value: string) => void;
}) {
  const [supported, setSupported] = useState<boolean | null>(null);
  const [status, setStatus] = useState<DictationStatus>('idle');
  const [message, setMessage] = useState(DEFAULT_MESSAGE);
  const [messageTone, setMessageTone] = useState<MessageTone>('quiet');
  const recognitionRef = useRef<SpeechRecognitionLike | null>(null);
  const microphoneReadyRef = useRef(false);
  const pressedRef = useRef(false);
  const mountedRef = useRef(true);
  const statusRef = useRef<DictationStatus>('idle');
  const valueRef = useRef(value);
  const insertionRef = useRef({ start: value.length, end: value.length });

  useEffect(() => {
    valueRef.current = value;
  }, [value]);

  const updateStatus = useCallback((nextStatus: DictationStatus) => {
    statusRef.current = nextStatus;
    if (mountedRef.current) setStatus(nextStatus);
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    const timer = window.setTimeout(() => {
      const hasSupport = Boolean(window.SpeechRecognition ?? window.webkitSpeechRecognition);
      setSupported(hasSupport);
      if (!hasSupport) {
        setMessage('Voice input is not supported in this browser. You can still type call instructions.');
      } else if (navigator.permissions) {
        // Resolve persisted permission outside the press handler. Recognition must start directly
        // from the later pointer/key event or Chrome can reject it after user activation expires.
        void navigator.permissions.query({ name: 'microphone' }).then((permission) => {
          if (permission.state === 'granted') microphoneReadyRef.current = true;
        }).catch(() => undefined);
      }
    }, 0);
    return () => {
      window.clearTimeout(timer);
      mountedRef.current = false;
      pressedRef.current = false;
      recognitionRef.current?.abort();
      recognitionRef.current = null;
    };
  }, []);

  const insertTranscript = useCallback((transcript: string) => {
    const text = transcript.trim();
    if (!text) return false;

    const current = valueRef.current;
    const start = Math.min(insertionRef.current.start, current.length);
    const end = Math.min(Math.max(insertionRef.current.end, start), current.length);
    const before = current.slice(0, start);
    const after = current.slice(end);
    const leadingSpace = before && !/\s$/.test(before) && !/^[,.;:!?)]/.test(text) ? ' ' : '';
    const trailingSpace = after && !/^\s/.test(after) && !/^[,.;:!?)]/.test(after) ? ' ' : '';
    const next = `${before}${leadingSpace}${text}${trailingSpace}${after}`;
    const caret = before.length + leadingSpace.length + text.length;

    valueRef.current = next;
    insertionRef.current = { start: caret, end: caret };
    onChange(next);
    window.requestAnimationFrame(() => textareaRef.current?.setSelectionRange(caret, caret));
    return true;
  }, [onChange, textareaRef]);

  const startRecognition = useCallback(() => {
    const Recognition = window.SpeechRecognition ?? window.webkitSpeechRecognition;
    if (!Recognition || !pressedRef.current) {
      updateStatus('idle');
      return;
    }

    const recognition = new Recognition();
    let addedText = false;
    let hadError = false;
    let started = false;
    let releasedBeforeStart = false;
    recognition.continuous = true;
    recognition.interimResults = false;
    recognition.lang = language;
    recognitionRef.current = recognition;

    recognition.onstart = () => {
      started = true;
      if (!pressedRef.current) {
        releasedBeforeStart = true;
        setMessage('Microphone access is ready. Hold the button again to speak.');
        setMessageTone('success');
        updateStatus('stopping');
        recognition.stop();
        return;
      }
      setMessage('Listening… release the button when you are finished.');
      setMessageTone('quiet');
      updateStatus('listening');
    };

    recognition.onresult = (event) => {
      for (let index = event.resultIndex; index < event.results.length; index += 1) {
        const result = event.results[index];
        if (result.isFinal && result.length > 0) {
          addedText = insertTranscript(result[0].transcript) || addedText;
        }
      }
    };

    recognition.onerror = (event) => {
      if (event.error === 'aborted') return;
      if (event.error === 'not-allowed' || event.error === 'service-not-allowed') {
        microphoneReadyRef.current = false;
      }
      hadError = true;
      setMessage(errorMessage(event.error));
      setMessageTone('error');
    };

    recognition.onend = () => {
      if (recognitionRef.current === recognition) recognitionRef.current = null;
      updateStatus('idle');
      if (!mountedRef.current || hadError) return;
      if (releasedBeforeStart) {
        return;
      } else if (addedText) {
        setMessage('Dictation added to the call instructions.');
        setMessageTone('success');
      } else if (started && pressedRef.current) {
        setMessage('Speech recognition stopped. Release, then hold the button to try again.');
        setMessageTone('error');
      } else if (!started || !pressedRef.current) {
        setMessage('No speech was detected. Hold the button and try again.');
        setMessageTone('error');
      }
    };

    setMessage('Starting voice input…');
    setMessageTone('quiet');
    updateStatus('starting');
    try {
      recognition.start();
    } catch {
      recognitionRef.current = null;
      updateStatus('idle');
      setMessage('Voice input could not start. Release, then hold the button to try again.');
      setMessageTone('error');
    }
  }, [insertTranscript, language, updateStatus]);

  const begin = useCallback(async () => {
    if (supported !== true || statusRef.current !== 'idle') return;
    pressedRef.current = true;
    updateStatus('starting');
    setMessage('Preparing voice input…');
    setMessageTone('quiet');
    const textarea = textareaRef.current;
    insertionRef.current = textarea
      ? { start: textarea.selectionStart, end: textarea.selectionEnd }
      : { start: valueRef.current.length, end: valueRef.current.length };

    // Once microphone access has been prepared, start synchronously in this user gesture. Awaiting
    // even a granted Permissions API query here can make Chrome report recognition as forbidden.
    if (microphoneReadyRef.current || !navigator.mediaDevices?.getUserMedia) {
      startRecognition();
      return;
    }

    updateStatus('requesting-permission');
    setMessage('Allow microphone access in your browser. After permission is granted, hold the button again to speak.');
    setMessageTone('quiet');
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      stream.getTracks().forEach((track) => track.stop());
      microphoneReadyRef.current = true;
      pressedRef.current = false;
      updateStatus('idle');
      setMessage('Microphone access is ready. Hold the button again to speak.');
      setMessageTone('success');
    } catch (reason) {
      pressedRef.current = false;
      updateStatus('idle');
      setMessage(mediaPermissionError(reason));
      setMessageTone('error');
    }
  }, [startRecognition, supported, textareaRef, updateStatus]);

  const end = useCallback(() => {
    pressedRef.current = false;
    const recognition = recognitionRef.current;
    if (!recognition) return;
    updateStatus('stopping');
    setMessage('Finishing dictation…');
    setMessageTone('quiet');
    try {
      recognition.stop();
    } catch {
      recognition.abort();
    }
  }, [updateStatus]);

  return {
    begin,
    end,
    isBusy: status !== 'idle',
    isListening: status === 'listening',
    message,
    messageTone,
    status,
    supported,
  };
}

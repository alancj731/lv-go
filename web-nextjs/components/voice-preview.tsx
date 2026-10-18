'use client';

import { LoaderCircle, Play, Square, VolumeX } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { Voice } from '@/lib/types';

type PlaybackState = 'idle' | 'loading' | 'playing' | 'error';

/**
 * Plays a voice's provider-hosted sample clip.
 *
 * Pass `key={voiceId}` at the call site: remounting on selection change is what stops the previous
 * voice's clip, and it keeps this component free of prop-sync logic.
 *
 * The clip is fetched straight from the provider CDN, so no API key is involved and nothing is
 * proxied through our backend. Audio is created lazily on first press: browsers only allow
 * playback that originates from a user gesture, and building it up front would also mean every
 * render of the setup page holds an unused media element.
 */
export function VoicePreview({ voice }: { voice: Voice | undefined }) {
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const [state, setState] = useState<PlaybackState>('idle');
  const previewUrl = voice?.preview_url ?? '';

  const stop = () => {
    const audio = audioRef.current;
    if (audio) {
      audio.pause();
      audio.currentTime = 0;
    }
  };

  // Stops playback when the selection changes (callers pass a `key` so this unmounts) and when the
  // page navigates away, so a clip can never outlive the control that started it.
  useEffect(() => () => stop(), []);

  if (!voice) return null;

  if (!previewUrl) {
    return (
      <span className="voice-preview muted" title="This voice has no sample clip">
        <VolumeX size={15} aria-hidden="true" />No preview
      </span>
    );
  }

  const toggle = () => {
    if (state === 'playing' || state === 'loading') {
      stop();
      setState('idle');
      return;
    }
    let audio = audioRef.current;
    if (!audio) {
      audio = new Audio(previewUrl);
      audio.preload = 'none';
      audio.addEventListener('playing', () => setState('playing'));
      audio.addEventListener('ended', () => setState('idle'));
      audio.addEventListener('pause', () => setState((current) => (current === 'playing' ? 'idle' : current)));
      audio.addEventListener('error', () => setState('error'));
      audioRef.current = audio;
    }
    setState('loading');
    void audio.play().catch(() => setState('error'));
  };

  const playing = state === 'playing' || state === 'loading';
  return (
    <span className="voice-preview">
      <button
        type="button"
        className="button button-secondary button-small"
        onClick={toggle}
        aria-label={playing ? `Stop preview of ${voice.display_name}` : `Play preview of ${voice.display_name}`}
      >
        {state === 'loading' ? (
          <LoaderCircle size={15} className="spin" aria-hidden="true" />
        ) : playing ? (
          <Square size={15} aria-hidden="true" />
        ) : (
          <Play size={15} aria-hidden="true" />
        )}
        {playing ? 'Stop' : 'Preview'}
      </button>
      {state === 'error' ? <small className="field-error" role="alert">Preview unavailable</small> : null}
    </span>
  );
}

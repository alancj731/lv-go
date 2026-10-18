import { describe, expect, it } from 'vitest';
import { buildPrompt } from './prompt.ts';
import { callContext } from './test-fixtures.ts';

describe('buildPrompt', () => {
  it('includes configured instructions and frozen context without provider details', () => {
    const prompt = buildPrompt(callContext());
    expect(prompt).toContain('Book an appointment.');
    expect(prompt).toContain('Tuesday afternoon');
    expect(prompt).toContain('Alan');
    expect(prompt).not.toContain('gpt-4.1-mini');
    expect(prompt).not.toContain('voice-1');
  });

  it('defines party roles and generic decision authority without task-specific policy', () => {
    const fixture = callContext();
    const prompt = buildPrompt({
      ...fixture,
      call: {
        ...fixture.call,
        instructions: 'Book a table for 2 this Friday.',
        caller_context: { preferred_name: 'Clare' },
        contact: { kind: 'business', display_name: 'Lucky Restaurant' },
      },
    });

    expect(prompt).toContain('Book a table for 2 this Friday.');
    expect(prompt).toContain('Clare');
    expect(prompt).toContain('Lucky Restaurant');
    expect(prompt).toContain('The caller is the customer you represent.');
    expect(prompt).toContain('The caller is not on this call and cannot be reached during it.');
    expect(prompt).toContain('Never address the destination as if they were the caller.');
    expect(prompt).toContain('You never initiate a transfer.');
    expect(prompt).toContain(
      'Do not end the call while the other party is still speaking',
    );
    expect(prompt).toContain('say "Thank you very much, goodbye." as your final line');
    expect(prompt).toContain(
      'Do not make choices or commitments that the caller did not authorize',
    );
    expect(prompt).toContain('An offered option is not proof');
    expect(prompt).toContain('Respond once to each completed turn');
    expect(prompt).not.toContain('Booking and Appointment Rules');
    expect(prompt).not.toContain('choose the earliest chronological option');
    expect(prompt).not.toContain('booking name');
  });

  it('gives the current call objective priority over reusable customer instructions', () => {
    const prompt = buildPrompt(callContext());
    const priority = prompt.slice(prompt.indexOf('# Instruction Priority'));

    expect(priority).toMatch(
      /3\. Current Call Objective[\s\S]*4\. Reusable Customer Agent Instructions/,
    );
  });

  it('handles an empty optional reusable prompt explicitly', () => {
    const fixture = callContext();
    const prompt = buildPrompt({
      ...fixture,
      agent: { ...fixture.agent, system_prompt: '' },
    });

    expect(prompt).toContain('No additional reusable instructions.');
  });

  it('renders missing call instructions and sparse context without inventing facts', () => {
    const fixture = callContext();
    const prompt = buildPrompt({
      ...fixture,
      call: {
        ...fixture.call,
        instructions: null,
        caller_context: {},
        contact: {},
      },
    });

    expect(prompt).toContain('No call-specific objective was provided.');
    expect(prompt).toContain('"caller_context": {}');
    expect(prompt).toContain('"destination": {}');
    expect(prompt).not.toContain('undefined');
  });
});

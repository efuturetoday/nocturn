import { TestBed } from '@angular/core/testing';
import { DOCUMENT } from '@angular/core';
import { Preferences } from '@capacitor/preferences';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { ThemeService } from './theme.service';

describe('ThemeService', () => {
  let root: HTMLElement;

  beforeEach(async () => {
    await Preferences.clear();
    TestBed.configureTestingModule({});
    root = TestBed.inject(DOCUMENT).documentElement;
  });

  afterEach(() => root.classList.remove('light', 'dark'));

  it('starts on System: no class, so the stylesheet follows the phone', async () => {
    const theme = TestBed.inject(ThemeService);
    await theme.restore();
    TestBed.tick();
    expect(theme.appearance()).toBe('system');
    expect(root.classList.contains('light')).toBe(false);
    expect(root.classList.contains('dark')).toBe(false);
  });

  it('puts exactly one mode class on <html> for a forced mode', async () => {
    const theme = TestBed.inject(ThemeService);
    await theme.set('light');
    TestBed.tick();
    expect(root.classList.contains('light')).toBe(true);
    expect(root.classList.contains('dark')).toBe(false);

    await theme.set('dark');
    TestBed.tick();
    expect(root.classList.contains('light')).toBe(false);
    expect(root.classList.contains('dark')).toBe(true);
    expect(theme.isDark()).toBe(true);
  });

  it('remembers the choice across a restart', async () => {
    await TestBed.inject(ThemeService).set('light');
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({});
    const again = TestBed.inject(ThemeService);
    await again.restore();
    expect(again.appearance()).toBe('light');
  });

  it('treats a stored value it does not know as System', async () => {
    await Preferences.set({ key: 'nocturn.appearance', value: 'sepia' });
    const theme = TestBed.inject(ThemeService);
    await theme.restore();
    expect(theme.appearance()).toBe('system');
  });
});

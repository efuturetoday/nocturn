import { describe, expect, it } from 'vitest';
import type { Profile } from '../../core/protocol/nocturn-protocol';
import { draftOf, draftProblem, missingWords, placeOf, withPlace } from './household';

const P: Profile = {
  places: [
    { name: 'home', address: 'Hauptstraße 1', lat: 52.5, lon: 13.4 },
    { name: 'work', address: 'Friedrichstraße 100' },
  ],
  missing: [],
  access: [],
};

describe('the household page', () => {
  it('checks a place as the daemon does', () => {
    const d = draftOf(null);
    expect(draftProblem({ ...d, name: '' }, [])).toContain('name');
    expect(draftProblem({ ...d, name: 'Home' }, ['home'])).toContain('already');
    expect(draftProblem({ ...d, name: 'gym', lat: '52' }, [])).toBe('Both coordinates, or neither.');
    expect(draftProblem({ ...d, name: 'gym', lat: '95', lon: '13' }, [])).toContain('Latitude');
    expect(draftProblem({ ...d, name: 'gym' }, [])).toContain('address');
    expect(draftProblem({ ...d, name: 'Schule', address: 'Am Park 2' }, [])).toBeNull();
  });

  it('puts an edited place where it stood, adds a new one last, removes one', () => {
    const edited = withPlace(P, 'home', placeOf({ name: 'house', address: '', lat: '1', lon: '2' }));
    expect(edited.places.map((p) => p.name)).toEqual(['house', 'work']);
    expect(edited.places[0]).toEqual({ name: 'house', lat: 1, lon: 2 });
    expect(withPlace(P, null, { name: 'gym', address: 'x' }).places.map((p) => p.name)).toEqual([
      'home',
      'work',
      'gym',
    ]);
    expect(withPlace(P, 'work', null).places.map((p) => p.name)).toEqual(['home']);
  });

  it('asks for what is missing in a sentence', () => {
    expect(missingWords(['places.home', 'language', 'timeZone'])).toBe(
      'a place called home, a language and a time zone',
    );
  });
});

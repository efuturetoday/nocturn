import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { AlertController, IonContent, IonModal } from '@ionic/angular/standalone';
import type { Place, Profile } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { ProfileService } from '../../core/services/profile.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import {
  confirmDestructive,
  NButton,
  NNote,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NSelect,
  NSheet,
  NState,
  NStrip,
  NToggle,
  sheetOptions,
  type Choice,
} from '../../shared/ui';
import {
  draftOf,
  draftProblem,
  FIELD_WORDS,
  LANGUAGES,
  missingWords,
  placeOf,
  placeSub,
  timeZones,
  withPlace,
  type PlaceDraft,
} from './household';

const UNITS: Choice[] = [
  { value: 'metric', label: 'Metric' },
  { value: 'imperial', label: 'Imperial' },
];

/**
 * The household profile (ADR-39): what the household is, typed, for the extensions that need it —
 * named places (home, work, any), the language, the units, the time zone — and which extension may
 * read which field. A place has an address of one line and its coordinates, typed in (this app
 * carries no location plugin, so the device's own position is not offered). Every change saves the
 * whole profile; the daemon sends it back to every device.
 */
@Component({
  selector: 'app-household',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPageHeader,
    NPageBody,
    NStrip,
    NSectionHead,
    NRow,
    NSelect,
    NToggle,
    NNote,
    NButton,
    NSheet,
    NState,
  ],
  template: `
    <n-page-header heading="Household profile" [sub]="ws.activeTitle() || 'Household'" back="/app/settings">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (profile(); as p) {
          <p class="lead">
            What the household’s extensions may be told about it. An extension reads only the fields it declares,
            and only once you let it, below. The assistant never reads your memory into them.
          </p>
          @if (p.missing.length) {
            <n-note tone="ask">Missing: {{ missing() }}.</n-note>
          }

          <n-section-head label="Places" [count]="p.places.length" />
          @for (pl of p.places; track pl.name) {
            <n-row [name]="pl.name" [sub]="sub(pl)" monoSub wrap interactive (click)="edit(pl)" />
          }
          <n-row action name="New place" sub="Home, work, the school: any name" interactive (click)="edit(null)" />

          <n-section-head label="Language and units" />
          <n-row name="Language" [sub]="p.language || 'Not set'" monoSub>
            <select
              class="pick"
              aria-label="Language"
              [disabled]="!conn.connected()"
              (change)="set({ language: $any($event.target).value })"
            >
              @if (!p.language) {
                <option value="" selected disabled>Choose</option>
              }
              @for (l of languages(); track l.tag) {
                <option [value]="l.tag" [selected]="l.tag === p.language">{{ l.label }}</option>
              }
            </select>
          </n-row>
          <n-row name="Units">
            <n-select
              class="units"
              size="sm"
              [options]="units"
              [value]="p.units || null"
              label="Units"
              (valueChange)="$event && set({ units: $any($event) })"
            />
          </n-row>
          <n-row name="Time zone" [sub]="p.timeZone || 'Not set'" monoSub>
            <select
              class="pick"
              aria-label="Time zone"
              [disabled]="!conn.connected()"
              (change)="set({ timeZone: $any($event.target).value })"
            >
              @if (!p.timeZone) {
                <option value="" selected disabled>Choose</option>
              }
              @for (z of zones; track z) {
                <option [value]="z" [selected]="z === p.timeZone">{{ z }}</option>
              }
            </select>
          </n-row>

          <n-section-head label="Extensions may read" />
          @for (a of p.access; track a.extension) {
            @for (f of a.fields; track f.field) {
              <n-row [name]="a.extension" mono [sub]="fieldWord(f.field)">
                <n-toggle
                  [checked]="f.granted"
                  [disabled]="!conn.connected()"
                  [label]="fieldWord(f.field) + ' for ' + a.extension"
                  (checkedChange)="profiles.grant(a.extension, f.field, $event)"
                />
              </n-row>
            }
          } @empty {
            <n-note>No installed extension reads the profile.</n-note>
          }
        } @else {
          <n-state kind="loading" [rows]="4" />
        }
      </n-page-body>
    </ion-content>

    <ion-modal
      [isOpen]="!!draft()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="draft.set(null)"
    >
      <ng-template>
        @if (draft(); as d) {
          <n-sheet
            label="Household · place"
            [heading]="editingName() === null ? 'New place' : editingName()!"
            dismissLabel="Close"
            (dismiss)="draft.set(null)"
          >
            <label class="field">
              <span class="label">Name</span>
              <input type="text" maxlength="32" autocomplete="off" placeholder="home" [value]="d.name" (input)="put('name', $event)" />
            </label>
            <label class="field">
              <span class="label">Address</span>
              <input
                type="text"
                maxlength="200"
                autocomplete="street-address"
                placeholder="Hauptstraße 1, 10827 Berlin"
                [value]="d.address"
                (input)="put('address', $event)"
              />
            </label>
            <div class="coords">
              <label class="field">
                <span class="label">Latitude</span>
                <input type="text" inputmode="decimal" placeholder="52.5200" [value]="d.lat" (input)="put('lat', $event)" />
              </label>
              <label class="field">
                <span class="label">Longitude</span>
                <input type="text" inputmode="decimal" placeholder="13.4050" [value]="d.lon" (input)="put('lon', $event)" />
              </label>
            </div>
            <p class="hint">Weather, fuel and departures need the coordinates; an address alone is for reading.</p>
            @if (tried() && problem(); as why) {
              <p class="why" role="alert">{{ why }}</p>
            }
            <button n-button kind="primary" block type="button" [disabled]="!conn.connected()" (click)="savePlace()">
              Save place
            </button>
            @if (editingName() !== null) {
              <n-row [name]="'Remove ' + editingName()" sub="Asks first; widgets that offer it stop offering it">
                <button n-button small kind="destructive" type="button" [disabled]="!conn.connected()" (click)="removePlace()">
                  Remove
                </button>
              </n-row>
            }
          </n-sheet>
        }
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './household.page.scss',
})
export class HouseholdPage {
  protected readonly profiles = inject(ProfileService);
  protected readonly conn = inject(ConnectionService);
  protected readonly ws = inject(WorkspaceService);
  private readonly alerts = inject(AlertController);

  protected readonly sheet = sheetOptions();
  protected readonly units = UNITS;
  protected readonly zones = timeZones();
  protected readonly profile = this.profiles.profile;

  protected readonly draft = signal<PlaceDraft | null>(null);
  /** The place being edited, by its name; null for a new one. */
  protected readonly editingName = signal<string | null>(null);
  protected readonly tried = signal(false);

  protected readonly missing = computed(() => missingWords(this.profile()?.missing ?? []));
  protected readonly languages = computed(() => {
    const own = this.profile()?.language;
    return own && !LANGUAGES.some((l) => l.tag === own) ? [{ tag: own, label: own }, ...LANGUAGES] : LANGUAGES;
  });
  protected readonly problem = computed(() => {
    const d = this.draft();
    const others = (this.profile()?.places ?? []).map((p) => p.name).filter((n) => n !== this.editingName());
    return d ? draftProblem(d, others) : null;
  });

  protected sub(p: Place): string {
    return placeSub(p);
  }

  protected fieldWord(f: string): string {
    return FIELD_WORDS[f] ?? f;
  }

  protected set(change: Partial<Profile>): void {
    const p = this.profile();
    if (p) this.profiles.save({ ...p, ...change });
  }

  protected edit(p: Place | null): void {
    this.editingName.set(p?.name ?? null);
    this.draft.set(draftOf(p));
    this.tried.set(false);
  }

  protected put(field: keyof PlaceDraft, e: Event): void {
    const value = (e.target as HTMLInputElement).value;
    this.draft.update((d) => (d ? { ...d, [field]: value } : d));
  }

  protected savePlace(): void {
    this.tried.set(true);
    const d = this.draft();
    const p = this.profile();
    if (!d || !p || this.problem()) return;
    this.profiles.save(withPlace(p, this.editingName(), placeOf(d)));
    this.draft.set(null);
  }

  protected async removePlace(): Promise<void> {
    const name = this.editingName();
    const p = this.profile();
    if (name === null || !p) return;
    const yes = await confirmDestructive(this.alerts, {
      header: `Remove ${name}?`,
      message: 'Widgets and extensions that use this place lose it; a widget that offered it waits for you again.',
      confirm: 'Remove',
    });
    if (!yes) return;
    this.profiles.save(withPlace(p, name, null));
    this.draft.set(null);
  }
}

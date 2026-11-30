import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  input,
  model,
  viewChild,
} from '@angular/core';
import { LucideSearch } from '@lucide/angular';
import { NClearKey } from './clear-key';

/**
 * A search field, the one in the app (the drawer's chats, Extensions, the permission tree): square, a
 * hairline outline, 40px drawn and a 44px target, a small search glyph and a quiet placeholder, and
 * the clear key only while there is text. No Ionic searchbar chrome. `value` is two-way. `quiet` is
 * the slim one under a list's head (the drawer's chats): 32px drawn, no outline, a hairline under
 * it that darkens while it has the focus; the target still reaches 44px.
 */
@Component({
  selector: 'n-search',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [LucideSearch, NClearKey],
  template: `
    <label class="field">
      <svg lucideSearch [size]="14" [strokeWidth]="1.75" aria-hidden="true" />
      <input
        #input
        type="search"
        autocapitalize="off"
        autocomplete="off"
        spellcheck="false"
        enterkeyhint="search"
        [placeholder]="placeholder()"
        [attr.aria-label]="label() || placeholder()"
        [value]="value()"
        (input)="value.set($any($event.target).value)"
      />
      @if (value()) {
        <button n-clear type="button" [label]="'Clear ' + (label() || placeholder()).toLowerCase()" (click)="clear()"></button>
      }
    </label>
  `,
  styleUrl: './search.scss',
  host: { '[class.quiet]': 'quiet()' },
})
export class NSearch {
  readonly value = model('');
  readonly placeholder = input('Search');
  /** What is searched, for a screen reader; the placeholder when absent. */
  readonly label = input<string>();
  /** The slim, outline-less field under a list's head. */
  readonly quiet = input(false, { transform: booleanAttribute });
  private readonly input = viewChild.required<ElementRef<HTMLInputElement>>('input');

  /** Put the caret in the field (a search opened by a header key). */
  focus(): void {
    this.input().nativeElement.focus({ preventScroll: true });
  }

  protected clear(): void {
    this.value.set('');
    this.input().nativeElement.value = '';
    this.focus();
  }
}

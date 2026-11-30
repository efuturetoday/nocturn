/** The one form renderer (internal/form's schema) and its checks; field kinds in registry.ts. */
export { FormComponent, type FormSecret } from './form';
export { FORM_FIELDS, fieldKind, type FieldKind } from './registry';
export type { Field, FieldFormat, FieldProperty, FieldRenderer } from './field';
export { fieldOrder, filledValues, formProblems, propertyProblem } from './check';

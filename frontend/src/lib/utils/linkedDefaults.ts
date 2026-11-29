import type { FieldSpec } from '../stores/nodeCatalog';

// linkedDefault returns a field's default for a value of the field its
// default_by names, falling back to the field's own default.
export function linkedDefault(field: FieldSpec, selector: unknown): unknown {
  const values = field.default_by?.values ?? {};
  const key = String(selector ?? '');
  return Object.prototype.hasOwnProperty.call(values, key) ? values[key] : field.default;
}

// followDefaults lists the updates a change to fieldId causes in fields whose
// default follows it. A dependent field moves to the new default only while
// it is empty or still holds the previous value's default, so an edited value
// survives. previous is the changed field's value before the change.
export function followDefaults(
  spec: FieldSpec[],
  values: Record<string, unknown>,
  fieldId: string,
  previous: unknown,
  next: unknown,
): [string, unknown][] {
  const updates: [string, unknown][] = [];
  for (const field of spec) {
    if (field.default_by?.field !== fieldId) continue;
    const current = values[field.id];
    if (current !== undefined && current !== '' && current !== linkedDefault(field, previous)) continue;
    const value = linkedDefault(field, next);
    updates.push([field.id, value === '' ? undefined : value]);
  }
  return updates;
}

// CLDR plural rule for Arabic. A message in locales/ar.yml lists six forms in this
// order: zero | one | two | few | many | other. vue-i18n picks one by index.
export function arabicPluralIndex(choice: number): number {
  const n = Math.abs(choice);
  if (n === 0) return 0;
  if (n === 1) return 1;
  if (n === 2) return 2;
  const mod = n % 100;
  if (mod >= 3 && mod <= 10) return 3;
  if (mod >= 11 && mod <= 99) return 4;
  return 5;
}

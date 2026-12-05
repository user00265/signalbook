export const PALETTE_OPTIONS = [
  {
    id: 'primer',
    name: 'Primer',
    summary: 'GitHub neutral paper and blue accent.',
    swatches: ['#F6F8FA', '#1F2328', '#0969DA', '#9A6700']
  },
  {
    id: 'slate',
    name: 'Slate',
    summary: 'Cool maritime steel surfaces with cobalt accent.',
    swatches: ['#F1F5F9', '#0F172A', '#1D4ED8', '#475569']
  },
  {
    id: 'amber',
    name: 'Amber',
    summary: 'Warm neutral canvas with shack-lamp amber accent.',
    swatches: ['#F8F7F4', '#1C1917', '#B45309', '#57534E']
  },
  {
    id: 'high-contrast',
    name: 'High contrast',
    summary: 'WCAG AAA contrast ratios with crisp borders.',
    swatches: ['#FFFFFF', '#000000', '#0033CC', '#A4000F']
  },
  {
    id: 'forest',
    name: 'Forest',
    summary: 'Soft sage-neutral surfaces with pine green accent.',
    swatches: ['#F4F7F5', '#0D1512', '#1B6B4A', '#3FB984']
  },
  {
    id: 'phosphor',
    name: 'Phosphor',
    summary: 'Cool instrument charcoal with SDR cyan-teal accent.',
    swatches: ['#F3F7F9', '#091318', '#0E7490', '#22D3EE']
  },
  {
    id: 'nord',
    name: 'Nord',
    summary: 'Polar frost surfaces with arctic blue accent.',
    swatches: ['#ECEFF4', '#2E3440', '#3B6EA5', '#88C0D0']
  },
  {
    id: 'night-red',
    name: 'Night red',
    summary: 'Low-glare warm black and crimson for dark-adapted shacks.',
    swatches: ['#FAF5F5', '#0D0909', '#9B1C1C', '#F87171']
  },
  {
    id: 'solarized',
    name: 'Solarized',
    summary: 'Warm parchment light and deep teal-slate dark surfaces.',
    swatches: ['#FDF6E3', '#002B36', '#268BD2', '#B58900']
  },
  {
    id: 'dracula',
    name: 'Dracula',
    summary: 'Crisp lavender-slate surfaces with violet accent.',
    swatches: ['#F7F6FA', '#1E1F29', '#6D4AFF', '#BD93F9']
  },
  {
    id: 'evergreen',
    name: 'Evergreen',
    summary: 'Warm olive-parchment surfaces with mossy green accent.',
    swatches: ['#F6F5F0', '#141915', '#3F6212', '#A3E635']
  },
  {
    id: 'oceanic',
    name: 'Oceanic',
    summary: 'Deep Atlantic navy surfaces with cerulean accent.',
    swatches: ['#F2F6FA', '#0A1622', '#0369A1', '#38BDF8']
  }
];

const PALETTE_ID_SET = new Set(PALETTE_OPTIONS.map((p) => p.id));

export function isValidPalette(id) {
  return typeof id === 'string' && PALETTE_ID_SET.has(id);
}

import { ProjectStatus } from '../bindings/cardivore/internal/store/models.js';

export interface ProjectStatusMeta {
  value: ProjectStatus;
  label: string;
  color: string;
  glow: string;
}

export const PROJECT_STATUS_COLUMNS: ProjectStatusMeta[] = [
  {
    value: ProjectStatus.ProjectStatusIndefinite,
    label: 'Indefinite',
    color: '#c084fc',
    glow: 'rgba(192, 132, 252, 0.72)',
  },
  {
    value: ProjectStatus.ProjectStatusTodo,
    label: 'To Do',
    color: '#71717a',
    glow: 'rgba(113, 113, 122, 0.5)',
  },
  {
    value: ProjectStatus.ProjectStatusBlocked,
    label: 'Blocked',
    color: '#f87171',
    glow: 'rgba(248, 113, 113, 0.7)',
  },
  {
    value: ProjectStatus.ProjectStatusInProgress,
    label: 'In Progress',
    color: '#60a5fa',
    glow: 'rgba(96, 165, 250, 0.7)',
  },
  {
    value: ProjectStatus.ProjectStatusDone,
    label: 'Done',
    color: '#4ade80',
    glow: 'rgba(74, 222, 128, 0.7)',
  },
];

export const normalizeProjectStatus = (status: ProjectStatus | string | undefined): ProjectStatus => {
  const found = PROJECT_STATUS_COLUMNS.find((c) => c.value === status);
  return found ? found.value : ProjectStatus.ProjectStatusIndefinite;
};

export const projectStatusMeta = (status: ProjectStatus | string | undefined): ProjectStatusMeta =>
  PROJECT_STATUS_COLUMNS.find((c) => c.value === status) ?? PROJECT_STATUS_COLUMNS[0];

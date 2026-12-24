import { api, read } from './client';

// Спільні запити читання. Функції сталі, тому їх можна передавати в useResource.
export const loadQueues = () => read(api.GET('/api/queues'));
export const loadSwaps = () => read(api.GET('/api/swaps'));
export const loadSubjects = () => read(api.GET('/api/subjects'));
export const loadProgress = () => read(api.GET('/api/labs'));
export const loadGroup = () => read(api.GET('/api/groups/me'));
export const loadWeek = (week: number) => read(api.GET('/api/schedule', { params: { query: { week } } }));
export const loadPeople = () => read(api.GET('/api/admin/students'));
export const loadReports = () => read(api.GET('/api/admin/reports'));
export const loadLog = () => read(api.GET('/api/admin/log'));
export const loadTimetable = () => read(api.GET('/api/admin/timetable'));
export const loadChangedDays = () => read(api.GET('/api/admin/replacements'));
export const loadSaturdays = () => read(api.GET('/api/admin/saturdays'));
export const loadImports = () => read(api.GET('/api/admin/imports'));
export const loadProposals = () => read(api.GET('/api/admin/proposals'));
export const loadRemaining = () => read(api.GET('/api/schedule/remaining'));
export const loadPolls = () => read(api.GET('/api/polls'));

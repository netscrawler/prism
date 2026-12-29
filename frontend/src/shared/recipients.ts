import { CircleCheck, CircleHelp, CircleMinus } from 'lucide-react';

export const channels = { tg: 'Telegram', max: 'MAX', email: 'Email', smb: 'SMB' };

export const alertScopes = {
  all: 'Все отчёты',
  reports: 'Выбранные отчёты',
  groups: 'Группы доступа',
  datasets: 'Наборы данных',
  panel: 'Панель дашборда',
};

const membershipStates = {
  member: { label: 'Бот в чате', Icon: CircleCheck },
  left: { label: 'Бот вышел', Icon: CircleMinus },
  unknown: { label: 'Участие бота не подтверждено', Icon: CircleHelp },
};

export function membershipState(value: keyof typeof membershipStates) {
  return membershipStates[value] ?? membershipStates.unknown;
}

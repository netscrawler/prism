import type { DashboardVisualization } from '../api';
import styles from './Visualization.module.css';

type View = Extract<DashboardVisualization, { intervals: unknown }>;
type Interval = View['intervals'][number];

export function timeLabels(
  zone: string,
  offset = 0,
  dateOnly = false,
  precision: Intl.DateTimeFormatOptions = {},
) {
  const options: Intl.DateTimeFormatOptions = {
    ...precision,
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    ...(!dateOnly && ({ hour: '2-digit', minute: '2-digit' } as const)),
  };
  try {
    return new Intl.DateTimeFormat('ru', { ...options, timeZone: zone }).format;
  } catch {
    const utc = new Intl.DateTimeFormat('ru', {
      ...options,
      timeZone: 'UTC',
      timeZoneName: undefined,
    });
    return (ms: number) => utc.format(ms + offset * 1000);
  }
}

const titles = {
  timeline: 'Временная шкала',
  gantt: 'Диаграмма Ганта',
  calendar: 'Календарь',
  state_history: 'История состояний',
};

function duration(ms: number) {
  const hours = Math.floor(ms / 3600000);
  const minutes = Math.floor(ms / 60000) % 60;
  const seconds = (ms % 60000) / 1000;
  return [
    hours && hours + ' ч',
    minutes && minutes + ' мин',
    seconds && seconds.toLocaleString('ru') + ' с',
  ]
    .filter(Boolean)
    .join(' ');
}

export function TimePanel({ view }: { view: View }) {
  const { kind, intervals, time_zone, time_offset_seconds } = view;
  const hasFraction = (unit: number) =>
    intervals.some(({ start, end }) => start % unit || end % unit);
  const format = timeLabels(time_zone, time_offset_seconds, false, {
    timeZoneName: time_zone === 'UTC' ? undefined : 'shortOffset',
    second: hasFraction(60000) ? '2-digit' : undefined,
    fractionalSecondDigits: hasFraction(1000) ? 3 : undefined,
  });
  const period = ({ start, end }: Interval) => (
    <span className={styles.period}>
      {format(start)}
      <br />
      {format(end)}
    </span>
  );
  return (
    <div
      className={styles.scroll + ' ' + styles.timePanel}
      tabIndex={0}
      role="region"
      aria-label={titles[kind]}
    >
      <table className={kind === 'calendar' ? styles.calendar : styles.scale}>
        <caption>{time_zone}</caption>
        {kind === 'calendar' ? (
          <Calendar intervals={intervals} period={period} />
        ) : (
          <Scale view={view} period={period} format={format} />
        )}
      </table>
    </div>
  );
}

type Period = (event: Interval) => React.ReactNode;

function Scale({
  view,
  period,
  format,
}: {
  view: View;
  period: Period;
  format: (ms: number) => string;
}) {
  const { kind, intervals } = view;
  const from = intervals[0]!.start;
  const to = Math.max(...intervals.map((i) => i.end));
  const history = kind === 'state_history';
  const gantt = kind === 'gantt';
  const rows = history
    ? [...intervals].sort((a, b) => a.label.localeCompare(b.label, 'ru'))
    : intervals;
  const colors = ['--sky', '--aqua', '--orange', '--second'];
  const states = new Map<string, string>();
  for (const { state } of rows)
    if (state && !states.has(state)) states.set(state, colors[states.size % colors.length]!);

  return (
    <>
      <thead>
        <tr>
          <th scope="col">{history ? 'Объект' : gantt ? 'Задача' : 'Событие'}</th>
          {history && <th scope="col">Состояние</th>}
          <th scope="col">
            <div className={styles.axis}>
              <span>{format(from)}</span>
              <span>{format(to)}</span>
            </div>
          </th>
          <th scope="col">Начало и окончание</th>
          {gantt && (
            <th scope="col" className={styles.numeric}>
              Длительность
            </th>
          )}
        </tr>
      </thead>
      <tbody>
        {rows.map((event, i) => {
          const { start, end, label, state } = event;
          return (
            <tr key={i}>
              <th scope="row">{label}</th>
              {history && <td>{state}</td>}
              <td>
                <div aria-hidden className={styles.track}>
                  <div
                    className={kind === 'timeline' ? styles.event : styles.task}
                    style={{
                      marginLeft: ((start - from) / (to - from)) * 100 + '%',
                      width: ((end - start) / (to - from)) * 100 + '%',
                      backgroundColor: 'var(' + (state ? states.get(state) : '--sky') + ')',
                    }}
                  />
                </div>
              </td>
              <td>{period(event)}</td>
              {gantt && <td className={styles.numeric}>{duration(end - start)}</td>}
            </tr>
          );
        })}
      </tbody>
    </>
  );
}

const weekdays = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'];

function Calendar({ intervals, period }: { intervals: Interval[]; period: Period }) {
  const days = new Map<string, Interval[]>();
  for (const event of intervals)
    for (const day of event.days ?? []) {
      if (!days.has(day)) days.set(day, []);
      days.get(day)!.push(event);
    }
  const weeks = new Map<number, string[]>();
  for (const day of [...days.keys()].sort()) {
    const date = new Date(day);
    const column = (date.getUTCDay() + 6) % 7;
    const monday = date.setUTCDate(date.getUTCDate() - column);
    if (!weeks.has(monday)) weeks.set(monday, []);
    weeks.get(monday)![column] = day;
  }
  return (
    <>
      <thead>
        <tr>
          {weekdays.map((name) => (
            <th scope="col" key={name}>
              {name}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {[...weeks].map(([monday, week]) => (
          <tr key={monday}>
            {weekdays.map((name, i) => {
              const day = week[i];
              return (
                <td key={name}>
                  {day && (
                    <>
                      <time dateTime={day}>{day.split('-').reverse().join('.')}</time>
                      {days.get(day)!.map((event, j) => (
                        <div key={j}>
                          {event.label}
                          {period(event)}
                        </div>
                      ))}
                    </>
                  )}
                </td>
              );
            })}
          </tr>
        ))}
      </tbody>
    </>
  );
}

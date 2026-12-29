import type { DashboardStatic } from '../api';
import css from './StaticPanel.module.css';

function markdown(line: string, index: number) {
  const Heading = line.startsWith('# ') ? 'h4' : 'div';
  const text = Heading === 'h4' ? line.slice(2) : line;
  return (
    <Heading key={index}>
      {text.split(/(\*\*[^*]+\*\*|\*[^*]+\*)/).map((part, i) => {
        if (i % 2 === 0) return part;
        return part.startsWith('**') ? (
          <strong key={i}>{part.slice(2, -2)}</strong>
        ) : (
          <em key={i}>{part.slice(1, -1)}</em>
        );
      })}
    </Heading>
  );
}

export function StaticPanel({ view }: { view: DashboardStatic }) {
  switch (view.kind) {
    case 'divider':
      return <hr className={css.divider} />;
    case 'image':
      return view.content.startsWith('data:image/png;base64,') ? (
        <img className={css.image} src={view.content} alt={view.label} />
      ) : (
        <span role="alert">Недопустимое изображение</span>
      );
    case 'link': {
      const url = URL.parse(view.content);
      if (!url || !/^https?:\/\/[^/\\\s]/i.test(view.content) || url.username || url.password)
        return <span role="alert">Недопустимая ссылка</span>;
      return (
        <a className={css.link} href={url.href} rel="noreferrer">
          {view.label}
        </a>
      );
    }
    case 'text':
    case 'markdown':
      // Ограничиваем число элементов DOM, сохраняя весь текст.
      return (
        <div className={css.text}>
          {view.kind === 'markdown' && view.content.length <= 32768
            ? view.content.split(/\r?\n/).map(markdown)
            : view.content}
        </div>
      );
  }
}

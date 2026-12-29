import { TextInput, type TextInputProps } from '@mantine/core';
import { Eye, EyeOff } from 'lucide-react';
import { useState } from 'react';
import styles from './AuthForm.module.css';

export function AuthInput({ label, type, ...props }: TextInputProps & { label: string }) {
  const [visible, setVisible] = useState(false);
  const Toggle = visible ? EyeOff : Eye;
  return (
    <TextInput
      {...props}
      label={label}
      type={visible ? 'text' : type}
      required
      withAsterisk={false}
      unstyled
      spellCheck={false}
      inputWrapperOrder={['label', 'input', 'description', 'error']}
      classNames={{
        root: styles.field,
        input: styles.input,
        wrapper: styles.wrapper,
        section: styles.section,
        error: styles.error,
        description: styles.hint,
      }}
      rightSection={
        type === 'password' && (
          <button
            type="button"
            className={styles.toggle}
            onClick={() => setVisible(!visible)}
            aria-label={`${visible ? 'Скрыть' : 'Показать'} ${label.toLowerCase()}`}
          >
            <Toggle size={15} aria-hidden="true" />
          </button>
        )
      }
    />
  );
}

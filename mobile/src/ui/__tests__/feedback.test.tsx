import { fireEvent, screen } from '@testing-library/react-native';

import { ApiError } from '@/api/errors';
import { renderWithProviders } from '@/test/render';

import * as ui from '../index';
import {
  Banner,
  EmptyState,
  ErrorState,
  SegmentedControl,
  SeverityBadge,
  SkeletonList,
  StatusDot,
} from '../index';

describe('SegmentedControl', () => {
  const options = [
    { value: 'code', label: 'Pairing code' },
    { value: 'password', label: 'Password' },
  ] as const;

  it('marks the selected option and reports changes', async () => {
    const onChange = jest.fn();
    await renderWithProviders(
      <SegmentedControl options={options} value="code" onChange={onChange} accessibilityLabel="How to sign in" />,
    );
    expect(screen.getByRole('radio', { name: 'Pairing code' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Password' })).not.toBeChecked();

    await fireEvent.press(screen.getByRole('radio', { name: 'Password' }));
    expect(onChange).toHaveBeenCalledWith('password');

    await fireEvent.press(screen.getByRole('radio', { name: 'Pairing code' }));
    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it('keeps every segment at least 44 pt tall', async () => {
    await renderWithProviders(
      <SegmentedControl options={options} value="code" onChange={jest.fn()} accessibilityLabel="How to sign in" />,
    );
    expect(screen.getByRole('radio', { name: 'Password' })).toHaveStyle({ minHeight: 44 });
  });
});

describe('Banner', () => {
  it('shows title, message and an action', async () => {
    const onAction = jest.fn();
    await renderWithProviders(
      <Banner tone="warning" title="Unencrypted connection" message="Use https." actionLabel="Learn more" onAction={onAction} />,
    );
    expect(screen.getByText('Unencrypted connection')).toBeOnTheScreen();
    expect(screen.getByText('Use https.')).toBeOnTheScreen();
    expect(screen.getByText('\u26A0\uFE0E')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Learn more' }));
    expect(onAction).toHaveBeenCalledTimes(1);
  });
});

describe('Banner level', () => {
  it('speaks its level', async () => {
    await renderWithProviders(<Banner tone="danger" title="Bad" />);
    expect(screen.getByLabelText('Error')).toBeOnTheScreen();
  });

  it('is a live region unless told not to announce itself', async () => {
    const view = await renderWithProviders(<Banner tone="warning" title="x" testID="b" />);
    expect(screen.getByTestId('b').props.accessibilityLiveRegion).toBe('polite');
    await view.rerender(<Banner tone="danger" title="x" testID="b" announce={false} />);
    expect(screen.getByTestId('b').props.accessibilityLiveRegion).toBe('none');
  });

  it('speaks its level in Chinese', async () => {
    await renderWithProviders(<Banner tone="warning" title="x" />, { language: 'zh-CN' });
    expect(screen.getByLabelText('警告')).toBeOnTheScreen();
  });
});

describe('EmptyState', () => {
  it('shows a header and an optional action', async () => {
    const onAction = jest.fn();
    await renderWithProviders(<EmptyState title="Alerts" message="Nothing yet." actionLabel="Add" onAction={onAction} />);
    expect(screen.getByRole('header', { name: 'Alerts' })).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Add' }));
    expect(onAction).toHaveBeenCalledTimes(1);
  });

  it('has no button without an action', async () => {
    await renderWithProviders(<EmptyState title="Alerts" />);
    expect(screen.queryByRole('button')).toBeNull();
  });
});

describe('ErrorState', () => {
  it('explains the error and retries', async () => {
    const onRetry = jest.fn();
    await renderWithProviders(<ErrorState error={new ApiError({ kind: 'network' })} onRetry={onRetry} />);
    expect(screen.getByText('Something went wrong')).toBeOnTheScreen();
    expect(screen.getByText(/Cannot reach the server/)).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it('speaks Chinese when the app does', async () => {
    await renderWithProviders(<ErrorState error={new Error('x')} onRetry={jest.fn()} />, { language: 'zh-CN' });
    expect(screen.getByText('出错了')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '重试' })).toBeOnTheScreen();
  });
});

describe('SkeletonList', () => {
  it('is one busy element for screen readers', async () => {
    await renderWithProviders(<SkeletonList rows={2} />);
    expect(screen.getByLabelText('Loading…')).toBeBusy();
  });
});

describe('StatusDot', () => {
  it('is labelled with the status', async () => {
    await renderWithProviders(<StatusDot status="offline" />);
    expect(screen.getByLabelText('Offline')).toBeOnTheScreen();
    expect(screen.queryByText('Offline')).toBeNull();
  });

  it('differs by shape, not only by color', async () => {
    await renderWithProviders(
      <>
        <StatusDot status="online" testID="on" size={10} />
        <StatusDot status="offline" testID="off" size={10} />
        <StatusDot status="unknown" testID="unk" size={10} />
      </>,
    );
    const shape = (id: string) => screen.getByTestId(id).children[0] as never;
    expect(shape('on')).toHaveStyle({ width: 10, height: 10, borderRadius: 5 });
    expect(shape('on')).not.toHaveStyle({ borderWidth: 2 });
    expect(shape('off')).toHaveStyle({ width: 10, height: 10, borderRadius: 5, borderWidth: 2 });
    expect(shape('unk')).toHaveStyle({ width: 10, height: 2 });
  });

  it('can show the label as text', async () => {
    await renderWithProviders(<StatusDot status="online" showLabel />);
    expect(screen.getByText('Online')).toBeOnTheScreen();
  });
});

describe('SeverityBadge', () => {
  it('shows the translated level', async () => {
    await renderWithProviders(<SeverityBadge severity="critical" />);
    expect(screen.getByLabelText('Critical')).toBeOnTheScreen();
  });

  it('uses the Chinese label', async () => {
    await renderWithProviders(<SeverityBadge severity="critical" />, { language: 'zh-CN' });
    expect(screen.getByText('严重')).toBeOnTheScreen();
  });
});

describe('ui index', () => {
  it('exports every component', () => {
    for (const name of [
      'AppText',
      'Screen',
      'Card',
      'Button',
      'TextField',
      'ListRow',
      'StatTile',
      'SegmentedControl',
      'Banner',
      'EmptyState',
      'ErrorState',
      'Skeleton',
      'SkeletonList',
      'StatusDot',
      'SeverityBadge',
      'Glass',
      'GlassGroup',
      'GlassBackdrop',
      'useGlassMode',
    ]) {
      expect([name, typeof (ui as Record<string, unknown>)[name]]).not.toEqual([name, 'undefined']);
    }
  });
});

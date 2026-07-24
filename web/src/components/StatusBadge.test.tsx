import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { StatusBadge } from '../components/StatusBadge';

describe('StatusBadge', () => {
  it('renders status text', () => {
    render(<StatusBadge status="Ready" />);
    expect(screen.getByText('Ready')).toBeInTheDocument();
  });

  it('renders unknown statuses without crashing', () => {
    render(<StatusBadge status="WeirdCustomStatus" />);
    expect(screen.getByText('WeirdCustomStatus')).toBeInTheDocument();
  });
});

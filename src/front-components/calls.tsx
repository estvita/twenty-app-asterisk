import { type ReactNode, useCallback, useEffect, useRef, useState } from 'react';
import { RestApiClient } from 'twenty-client-sdk/rest';
import { defineFrontComponent, PageLayoutType, STANDARD_OBJECT } from 'twenty-sdk/define';
import {
  enqueueSnackbar,
  openSidePanelPage,
  SidePanelPages,
  useLocale,
  useRecordId,
  useTranslate,
} from 'twenty-sdk/front-component';
import { LightIconButton, SearchInput, SegmentedControl } from 'twenty-ui/components/input';
import {
  IconCalendar,
  IconCircleDot,
  IconClock,
  IconHash,
  IconHeadphones,
  IconPhone,
  IconPlayerPlay,
  IconPlayerStop,
  IconUser,
} from 'twenty-ui/icon';
import { Avatar, Tag, type TagColor } from 'twenty-ui/primitives/data-display';
import { Button, Input } from 'twenty-ui/primitives/input';
import { Text } from 'twenty-ui/primitives/typography';
import { useTheme } from 'twenty-ui/theme';

import { CALLS_COMPONENT_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { type AgentAnswer } from 'src/lib/agent-client';
import { groupByContact, type HistoryItem, mergeHistory } from 'src/lib/call-history';
import { type CallsPage, loadCalls, loadPhones } from 'src/lib/calls-api';
import { describeProblem } from 'src/lib/problems';

const REFRESH_MS = 30_000;
const SEARCH_DELAY_MS = 300;

// The look of Twenty's own record table.
const TABLE = 'asterisk-calls';
const TABLE_CSS = `
.${TABLE} { border-collapse: separate; border-spacing: 0; font-size: var(--t-font-size-md); color: var(--t-font-color-secondary); }
.${TABLE} th, .${TABLE} td { height: 32px; padding: 0 8px; box-sizing: border-box; text-align: left; white-space: nowrap;
  border-bottom: 1px solid var(--t-border-color-light); border-right: 1px solid var(--t-border-color-light); }
.${TABLE} th:last-child, .${TABLE} td:last-child { border-right: 0; }
.${TABLE} tbody tr:last-child td { border-bottom: 0; }
.${TABLE} th { color: var(--t-font-color-tertiary); font-weight: var(--t-font-weight-medium); }
.${TABLE} .head, .${TABLE} .contact { display: flex; align-items: center; gap: 4px; }
.${TABLE} .contact { gap: 8px; max-width: 240px; color: var(--t-font-color-primary); }
.${TABLE} .contact span { overflow: hidden; text-overflow: ellipsis; }
.${TABLE} .number { font-variant-numeric: tabular-nums; }
.${TABLE} .call:hover td { background: var(--t-background-transparent-light); }
.${TABLE} .link { all: unset; cursor: pointer; }
.${TABLE} .link:hover, .${TABLE} .link:focus-visible { text-decoration: underline; }
.${TABLE} .link:disabled { cursor: default; opacity: 0.5; text-decoration: none; }
.${TABLE} .empty { color: var(--t-font-color-tertiary); }
.${TABLE} audio { display: block; width: 100%; height: 32px; }
`;

const useTableStyles = () => {
  useEffect(() => {
    const style = document.createElement('style');
    style.textContent = TABLE_CSS;
    document.head.appendChild(style);
    return () => {
      document.head.removeChild(style);
    };
  }, []);
};

const formatDuration = (seconds: number) => `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;

type Dial = { dial: (number: string) => void; dialing: string | null };

// Rings the member's own phone; the PBX calls the number once the member has picked up.
const useDial = (): Dial => {
  const { t } = useTranslate();
  const [dialing, setDialing] = useState<string | null>(null);

  const dial = async (number: string) => {
    setDialing(number);
    try {
      const { problem } = await new RestApiClient().post<AgentAnswer>('/s/asterisk/dial', { to: number });
      void enqueueSnackbar(
        problem
          ? { message: describeProblem(t, problem), variant: 'warning' }
          : { message: t('Your phone is ringing. Pick it up to call {number}.', { number }), variant: 'success' },
      );
    } catch {
      void enqueueSnackbar({ message: t('Could not start the call. Try again.'), variant: 'error' });
    } finally {
      setDialing(null);
    }
  };
  return { dial: (number) => void dial(number), dialing };
};

const DialField = ({ dial, dialing }: Dial) => {
  const { t } = useTranslate();
  const theme = useTheme();
  const [number, setNumber] = useState('');
  const canDial = /\d/.test(number) && dialing === null;

  return (
    <div style={{ display: 'flex', gap: theme.spacing['2'], maxWidth: 440 }}>
      <Input
        style={{ flex: 1 }}
        type="tel"
        autoComplete="off"
        aria-label={t('Number to call')}
        placeholder={t('Number to call')}
        value={number}
        onValueChange={(value) => setNumber(value)}
        onKeyDown={(event) => {
          if (event.key === 'Enter' && canDial) dial(number.trim());
        }}
      />
      <Button
        variant="solid"
        color="accent"
        startIcon={<IconPhone />}
        loading={dialing !== null}
        disabled={!canDial}
        onClick={() => dial(number.trim())}
      >
        {t('Call')}
      </Button>
    </div>
  );
};

const PersonPhones = ({ personId, dial, dialing }: Dial & { personId: string }) => {
  const { t } = useTranslate();
  const theme = useTheme();
  const [phones, setPhones] = useState<string[]>();

  useEffect(() => {
    let isActive = true;
    loadPhones(personId)
      .then((loaded) => {
        if (isActive) setPhones(loaded);
      })
      .catch(() => void enqueueSnackbar({ message: t('Could not load the numbers. Reload the page.'), variant: 'error' }));
    return () => {
      isActive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [personId]);

  if (!phones) return null;
  if (phones.length === 0) return <Text color="tertiary">{t('This person has no phone number.')}</Text>;
  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: theme.spacing['2'] }}>
      {phones.map((phone) => (
        <Button
          key={phone}
          startIcon={<IconPhone />}
          aria-label={t('Call {number}', { number: phone })}
          loading={dialing === phone}
          disabled={dialing !== null}
          onClick={() => dial(phone)}
        >
          {phone}
        </Button>
      ))}
    </div>
  );
};

// The calls of a person or of everybody, refreshed regularly.
const useCalls = (personId: string | null, search: string) => {
  const { t } = useTranslate();
  const [page, setPage] = useState<CallsPage>();
  const [loadingMore, setLoadingMore] = useState(false);
  // An answer to an earlier search may come after the answer to the current one.
  const current = useRef(0);

  const refresh = useCallback(
    async (isNew: boolean) => {
      const asked = current.current;
      try {
        const fresh = await loadCalls({ personId, search });
        if (asked !== current.current) return;
        setPage((shown) => (isNew || !shown ? fresh : { ...shown, items: mergeHistory(fresh.items, shown.items) }));
      } catch {
        if (isNew && asked === current.current) {
          void enqueueSnackbar({ message: t('Could not load the calls. Reload the page.'), variant: 'error' });
        }
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [personId, search],
  );

  useEffect(() => {
    current.current += 1;
    void refresh(true);
    const timer = setInterval(() => void refresh(false), REFRESH_MS);
    return () => {
      current.current += 1;
      clearInterval(timer);
    };
  }, [refresh]);

  const loadMore = async () => {
    if (!page?.nextCursor) return;
    const asked = current.current;
    setLoadingMore(true);
    try {
      const next = await loadCalls({ personId, search, after: page.nextCursor });
      if (asked === current.current) {
        setPage((shown) => ({ items: mergeHistory(shown?.items ?? [], next.items), nextCursor: next.nextCursor }));
      }
    } catch {
      void enqueueSnackbar({ message: t('Could not load the calls. Reload the page.'), variant: 'error' });
    } finally {
      setLoadingMore(false);
    }
  };
  return { page, loadMore: () => void loadMore(), loadingMore };
};

const useStatusTag = () => {
  const { t } = useTranslate();
  return ({ status, isOutgoing }: HistoryItem): { label: string; color: TagColor } => {
    switch (status) {
      case 'NO_ANSWER':
        return isOutgoing ? { label: t('No answer'), color: 'gray' } : { label: t('Missed'), color: 'red' };
      case 'BUSY':
        return { label: t('Busy'), color: 'orange' };
      case 'FAILED':
        return { label: t('Failed'), color: 'red' };
      case 'VOICEMAIL':
        return { label: t('Voicemail'), color: 'purple' };
      default:
        return isOutgoing ? { label: t('Outgoing'), color: 'blue' } : { label: t('Incoming'), color: 'green' };
    }
  };
};

type Row = { key: string; call: HistoryItem; name: string; personId: string | null; count?: number };

const CallTable = ({
  rows,
  isGrouped,
  hasContacts,
  hasMore,
  emptyText,
  dial,
  dialing,
}: Dial & { rows: Row[]; isGrouped: boolean; hasContacts: boolean; hasMore: boolean; emptyText: string }) => {
  const { t } = useTranslate();
  const theme = useTheme();
  const locale = useLocale();
  const statusTag = useStatusTag();
  const [playing, setPlaying] = useState<string | null>(null);
  useTableStyles();
  const iconSize = theme.icon.size.sm;
  const columnCount = hasContacts ? 6 : 5;

  const head = (icon: ReactNode, label: string) => (
    <th>
      <span className="head">
        {icon}
        {label}
      </span>
    </th>
  );
  const formatDate = (date: string) =>
    new Date(date).toLocaleString(locale, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
  const openPerson = (recordId: string) => {
    openSidePanelPage({ page: SidePanelPages.ViewRecord, recordId, objectNameSingular: 'person' }).catch(
      () => void enqueueSnackbar({ message: t('Could not open the contact.'), variant: 'error' }),
    );
  };

  return (
    // On a narrow screen the table scrolls sideways.
    <div style={{ overflowX: 'auto', maxWidth: '100%' }}>
      <table className={TABLE}>
        <thead>
          <tr>
            {hasContacts && head(<IconUser size={iconSize} />, t('Contact'))}
            {head(<IconPhone size={iconSize} />, t('Number'))}
            {isGrouped ? head(<IconHash size={iconSize} />, t('Calls')) : head(<IconCircleDot size={iconSize} />, t('Status'))}
            {head(<IconCalendar size={iconSize} />, isGrouped ? t('Last call') : t('Date'))}
            {head(<IconClock size={iconSize} />, t('Duration'))}
            {head(<IconHeadphones size={iconSize} />, t('Recording'))}
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 && (
            <tr>
              <td className="empty" colSpan={columnCount}>
                {emptyText}
              </td>
            </tr>
          )}
          {rows.flatMap(({ key, call, name, personId, count }) => {
            const tag = statusTag(call);
            const isPlaying = playing === call.id && call.recordingUrl !== null;
            const playLabel = isPlaying ? t('Stop the recording') : t('Listen to the recording');
            const row = (
              <tr key={key} className="call">
                {hasContacts && (
                  <td>
                    <span className="contact">
                      <Avatar size="sm" name={name || '?'} colorSeed={call.number} />
                      {personId ? (
                        <button type="button" className="link" title={t('Open the contact')} onClick={() => openPerson(personId)}>
                          <span>{name}</span>
                        </button>
                      ) : (
                        <span>{name || t('Hidden number')}</span>
                      )}
                    </span>
                  </td>
                )}
                <td className="number">
                  {call.number && (
                    <button
                      type="button"
                      className="link"
                      title={t('Call {number}', { number: call.number })}
                      disabled={dialing !== null}
                      onClick={() => dial(call.number)}
                    >
                      {call.number}
                    </button>
                  )}
                </td>
                <td className="number">
                  {/* Only the calls loaded so far are counted. */}
                  {isGrouped ? `${count}${hasMore ? '+' : ''}` : <Tag color={tag.color}>{tag.label}</Tag>}
                </td>
                <td>{call.startedAt && formatDate(call.startedAt)}</td>
                <td className="number">{call.seconds !== null && formatDuration(call.seconds)}</td>
                <td>
                  {call.recordingUrl && (
                    <LightIconButton
                      size="sm"
                      aria-label={playLabel}
                      tooltip={playLabel}
                      onClick={() => setPlaying(isPlaying ? null : call.id)}
                    >
                      {isPlaying ? <IconPlayerStop size={iconSize} /> : <IconPlayerPlay size={iconSize} />}
                    </LightIconButton>
                  )}
                </td>
              </tr>
            );
            if (!isPlaying) return [row];
            return [
              row,
              <tr key={`${key}:player`}>
                <td colSpan={columnCount}>
                  <audio controls autoPlay preload="none" src={call.recordingUrl ?? undefined} onEnded={() => setPlaying(null)} />
                </td>
              </tr>,
            ];
          })}
        </tbody>
      </table>
    </div>
  );
};

const Calls = () => {
  const { t } = useTranslate();
  const theme = useTheme();
  // Set on the page of a person and in the side panel.
  const personId = useRecordId();
  const dialer = useDial();
  const [query, setQuery] = useState('');
  const [search, setSearch] = useState('');
  const [view, setView] = useState<'calls' | 'contacts'>('calls');
  const { page, loadMore, loadingMore } = useCalls(personId, search);
  const isGrouped = view === 'contacts' && !personId;

  useEffect(() => {
    const timer = setTimeout(() => setSearch(query.trim()), SEARCH_DELAY_MS);
    return () => clearTimeout(timer);
  }, [query]);

  const rows: Row[] = isGrouped
    ? groupByContact(page?.items ?? []).map(({ last, ...group }) => ({ key: last.number, call: last, ...group }))
    : (page?.items ?? []).map((call) => ({ key: call.id, call, name: call.name, personId: call.personId }));

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: theme.spacing['3'], padding: theme.spacing['3'] }}>
      {personId ? <PersonPhones personId={personId} {...dialer} /> : <DialField {...dialer} />}
      {!personId && (
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: theme.spacing['2'] }}>
          <div style={{ width: 240 }}>
            <SearchInput
              size="sm"
              value={query}
              onValueChange={(value) => setQuery(value)}
              placeholder={t('Search by name or number')}
              aria-label={t('Search by name or number')}
            />
          </div>
          <SegmentedControl<'calls' | 'contacts'>
            size="sm"
            aria-label={t('Show calls')}
            value={view}
            onValueChange={(value) => setView(value)}
            options={[
              { value: 'calls', label: t('All calls') },
              { value: 'contacts', label: t('By contact') },
            ]}
          />
        </div>
      )}
      {page && (
        <CallTable
          rows={rows}
          isGrouped={isGrouped}
          hasContacts={!personId}
          hasMore={Boolean(page.nextCursor)}
          emptyText={search ? t('No calls found.') : t('No calls yet.')}
          {...dialer}
        />
      )}
      {page?.nextCursor && (
        <div>
          <Button size="sm" loading={loadingMore} disabled={loadingMore} onClick={loadMore}>
            {t('Show more')}
          </Button>
        </div>
      )}
    </div>
  );
};

export default defineFrontComponent({
  universalIdentifier: CALLS_COMPONENT_UNIVERSAL_IDENTIFIER,
  name: 'asterisk-calls',
  description: 'Calls a number from the phone of the member and lists the calls of a person or of the workspace.',
  widgetAvailability: {
    pageLayoutType: PageLayoutType.RECORD_PAGE,
    objectUniversalIdentifiers: [STANDARD_OBJECT.person.universalIdentifier],
  },
  component: Calls,
});

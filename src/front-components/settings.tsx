import 'twenty-ui/style.css';

import { useEffect, useRef, useState } from 'react';
import { RestApiClient } from 'twenty-client-sdk/rest';
import { defineFrontComponent } from 'twenty-sdk/define';
import { enqueueSnackbar, useColorScheme, useLocale, useTranslate } from 'twenty-sdk/front-component';
import { InlineBanner } from 'twenty-ui/components/feedback';
import { Section } from 'twenty-ui/components/layout';
import { Avatar } from 'twenty-ui/primitives/data-display';
import { Button, Field, Input, Radio, RadioGroup, Switch } from 'twenty-ui/primitives/input';
import { Card } from 'twenty-ui/primitives/surfaces';
import { OverflowingTextWithTooltip, Text } from 'twenty-ui/primitives/typography';
import { THEME_DARK, THEME_LIGHT, themeCssVariables, ThemeProvider } from 'twenty-ui/theme';

import {
  AGENT_URL_KEY,
  CONTACT_CREATION,
  CONTACT_CREATION_KEY,
  CONTEXTS_KEY,
  COUNTRY_KEY,
  DIAL_FORMAT,
  DIAL_FORMAT_KEY,
  EXTENSIONS_KEY,
  FOUND_CONTEXTS_KEY,
  RECORDINGS_KEY,
  SECRET_KEY,
  SECRET_MIN_LENGTH,
  SYNC_REQUEST_KEY,
  VOICEMAIL_KEY,
} from 'src/constants/settings';
import { SETTINGS_COMPONENT_UNIVERSAL_IDENTIFIER } from 'src/constants/universal-identifiers';
import { type AgentAnswer } from 'src/lib/agent-client';
import {
  type ContextChoices,
  type ContextKind,
  contextNames,
  type FoundContexts,
  kindOf,
  parseChoices,
  parseFound,
} from 'src/lib/contexts';
import { type Extensions, findSharedExtension, parseExtensions, splitExtensions } from 'src/lib/extensions';
import { describeProblem } from 'src/lib/problems';
import { loadMembers, loadVariables, type Member, saveVariable } from 'src/lib/settings-api';

const column = (gap: string) => ({ display: 'flex', flexDirection: 'column', gap }) as const;
const row = { display: 'flex', alignItems: 'center', gap: themeCssVariables.spacing[2] } as const;

const SYNC_CHECK_MS = 2_000;
const SYNC_TIMEOUT_MS = 90_000;

// The name of a two-letter country, or undefined when there is no such country.
const countryName = (code: string, locale?: string) =>
  /^[A-Z]{2}$/.test(code) ? new Intl.DisplayNames(locale, { type: 'region', fallback: 'none' }).of(code) : undefined;

const generateSecret = () =>
  [...crypto.getRandomValues(new Uint8Array(SECRET_MIN_LENGTH))].map((byte) => byte.toString(16).padStart(2, '0')).join('');

// Saves a variable and tells the result; false when it was not saved.
const useSave = () => {
  const { t } = useTranslate();
  const [saving, setSaving] = useState(false);
  const save = async (key: string, value: string) => {
    setSaving(true);
    try {
      await saveVariable(key, value);
      void enqueueSnackbar({ message: t('Settings saved'), variant: 'success' });
      return true;
    } catch {
      void enqueueSnackbar({ message: t('Could not save the settings. Try again.'), variant: 'error' });
      return false;
    } finally {
      setSaving(false);
    }
  };
  return { save, saving };
};

const ConnectionSection = ({ isSecretSaved }: { isSecretSaved: boolean }) => {
  const { t } = useTranslate();
  const { save, saving } = useSave();
  const [secret, setSecret] = useState('');
  const [isSaved, setIsSaved] = useState(isSecretSaved);
  const isTooShort = secret.length > 0 && secret.length < SECRET_MIN_LENGTH;

  return (
    <Section.Root>
      <Section.Header
        title={t('Connection')}
        description={t('The agent of your PBX signs its requests with this secret.')}
      />
      <Field.Root invalid={isTooShort}>
        <Field.Label>{t('Secret')}</Field.Label>
        <div style={row}>
          <Input
            style={{ flex: 1 }}
            autoComplete="off"
            value={secret}
            placeholder={isSaved ? '••••••••••••••••' : ''}
            onValueChange={(value) => setSecret(value.trim())}
          />
          <Button onClick={() => setSecret(generateSecret())}>{t('Generate')}</Button>
          <Button
            loading={saving}
            disabled={saving || !secret || isTooShort}
            onClick={async () => {
              if (await save(SECRET_KEY, secret)) setIsSaved(true);
            }}
          >
            {t('Save')}
          </Button>
        </div>
        {isTooShort ? (
          <Field.Error match>{t('At least {count} characters', { count: SECRET_MIN_LENGTH })}</Field.Error>
        ) : (
          <Field.Description>
            {t('Copy the same value to config.ini of the agent before you leave this page: it is not shown again.')}
          </Field.Description>
        )}
      </Field.Root>
    </Section.Root>
  );
};

// Asks the agent for the contexts of the PBX and waits for its answer: the agent checks for requests regularly.
const useSync = (savedFound: FoundContexts | undefined) => {
  const { t } = useTranslate();
  const [found, setFound] = useState(savedFound);
  const [syncing, setSyncing] = useState(false);
  const isOpen = useRef(true);
  useEffect(() => {
    isOpen.current = true;
    return () => {
      isOpen.current = false;
    };
  }, []);

  const waitForAnswer = async (request: string) => {
    const deadline = Date.now() + SYNC_TIMEOUT_MS;
    while (isOpen.current && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, SYNC_CHECK_MS));
      const answer = parseFound((await loadVariables())[FOUND_CONTEXTS_KEY]);
      if (answer?.request === request) return answer;
    }
    return undefined;
  };

  const sync = async () => {
    setSyncing(true);
    try {
      const request = new Date().toISOString();
      await saveVariable(SYNC_REQUEST_KEY, request);
      const answer = await waitForAnswer(request);
      if (!isOpen.current) return;
      if (answer) setFound(answer);
      else void enqueueSnackbar({ message: t('The agent has not answered. Check that it is running.'), variant: 'error' });
    } catch {
      void enqueueSnackbar({ message: t('Could not synchronize. Try again.'), variant: 'error' });
    } finally {
      setSyncing(false);
    }
  };
  return { found, sync, syncing };
};

const ContextsSection = ({
  saved,
  savedFound,
  country,
}: {
  saved: ContextChoices;
  savedFound: FoundContexts | undefined;
  country: string;
}) => {
  const { t } = useTranslate();
  const { save, saving } = useSave();
  const { found, sync, syncing } = useSync(savedFound);
  const [choices, setChoices] = useState(saved);
  const [isChanged, setIsChanged] = useState(false);
  const names = contextNames(choices, found);
  const kinds: { value: ContextKind; label: string }[] = [
    { value: 'external', label: t('External') },
    { value: 'internal', label: t('Internal') },
    { value: 'exclude', label: t('Exclude') },
  ];
  const problems: Record<string, string> = {
    DISCONNECTED: t('The agent has no connection to Asterisk. Check the AMI address, user and password in its config.ini.'),
    FORBIDDEN: t('Asterisk does not show its phones and trunks. Give the AMI user the "system" write permission.'),
    FAILED: t('Asterisk did not list its phones and trunks. The log of the agent tells why.'),
  };
  const hasBothSides = (['external', 'internal'] as const).every((kind) =>
    names.some((name) => kindOf(choices, name) === kind),
  );
  const hasWrongCountry = names.some((name) => choices[name]?.country && !countryName(choices[name].country));

  const change = (name: string, choice: ContextChoices[string]) => {
    // The page draws a change with a delay, so the next one may come before it.
    setChoices((current) => ({ ...current, [name]: choice }));
    setIsChanged(true);
  };

  const remove = (name: string) => {
    setChoices((current) => Object.fromEntries(Object.entries(current).filter(([other]) => other !== name)));
    setIsChanged(true);
  };

  const findContext = (name: string) => found?.contexts.find((candidate) => candidate.name === name);
  const describe = (name: string) => {
    const context = findContext(name);
    if (!context) return t('Not on the PBX now');
    const endpoints = context.endpoints.join(', ');
    const more = context.total - context.endpoints.length;
    return more > 0 ? t('{endpoints} and {count} more', { endpoints, count: more }) : endpoints;
  };

  return (
    <Section.Root>
      <Section.Header
        title={t('Contexts')}
        description={t(
          'External: trunks, where clients call from. Internal: phones of employees. Exclude: calls that Twenty does not need.',
        )}
        actions={
          <Button loading={syncing} disabled={syncing} onClick={() => void sync()}>
            {t('Sync with the PBX')}
          </Button>
        }
      />
      <div style={column(themeCssVariables.spacing[3])}>
        {found?.problem && (
          <InlineBanner color="red">
            <Text>{problems[found.problem]}</Text>
          </InlineBanner>
        )}
        {names.length === 0 ? (
          <Text color="tertiary">
            {t('No contexts yet. The agent sends them when it connects to Asterisk.')}
          </Text>
        ) : (
          <>
            {!hasBothSides && (
              <Text color="secondary">
                {t('Calls are saved once there is at least one external and one internal context.')}
              </Text>
            )}
            <Card.Root fullWidth>
              {names.map((name, index) => {
                const kind = kindOf(choices, name);
                const ownCountry = choices[name]?.country ?? '';
                return (
                  <Card.Content key={name} divider={index < names.length - 1}>
                    <div style={row}>
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <OverflowingTextWithTooltip text={name} />
                        <Text size="sm" color="tertiary">
                          {describe(name)}
                        </Text>
                      </div>
                      {!findContext(name) && (
                        <Button size="sm" onClick={() => remove(name)}>
                          {t('Remove')}
                        </Button>
                      )}
                      {kind === 'external' && (
                        <div style={{ width: themeCssVariables.spacing[14] }}>
                          <Input
                            aria-label={t('Country of {name}', { name })}
                            aria-invalid={Boolean(ownCountry) && !countryName(ownCountry)}
                            autoComplete="off"
                            maxLength={2}
                            placeholder={country}
                            value={ownCountry}
                            onValueChange={(value) => change(name, { kind, country: value.trim().toUpperCase() || undefined })}
                          />
                        </div>
                      )}
                      <RadioGroup
                        aria-label={name}
                        orientation="horizontal"
                        value={kind ?? ''}
                        onValueChange={(value) => change(name, { kind: value as ContextKind })}
                        style={{ ...row, gap: themeCssVariables.spacing[4] }}
                      >
                        {kinds.map(({ value, label }) => (
                          <label key={value} style={row}>
                            <Radio value={value} />
                            <Text>{label}</Text>
                          </label>
                        ))}
                      </RadioGroup>
                    </div>
                  </Card.Content>
                );
              })}
            </Card.Root>
            <div style={row}>
              <Button
                variant="solid"
                color="accent"
                loading={saving}
                disabled={saving || !isChanged || hasWrongCountry}
                onClick={async () => {
                  if (await save(CONTEXTS_KEY, JSON.stringify(choices))) setIsChanged(false);
                }}
              >
                {t('Save contexts')}
              </Button>
              <Text size="sm" color="tertiary">
                {t('The agent applies the changes within a minute.')}
              </Text>
            </div>
          </>
        )}
      </div>
    </Section.Root>
  );
};

const SettingSwitch = ({ setting, saved, label }: { setting: string; saved: boolean; label: string }) => {
  const { save, saving } = useSave();
  const [isOn, setIsOn] = useState(saved);

  const change = async (value: boolean) => {
    setIsOn(value);
    if (!(await save(setting, String(value)))) setIsOn(!value);
  };

  return (
    // Inside the label the switch would get each click twice.
    <div style={row}>
      <Switch id={setting} checked={isOn} disabled={saving} onCheckedChange={(value) => void change(value)} />
      <label htmlFor={setting}>
        <Text>{label}</Text>
      </label>
    </div>
  );
};

const CallsSection = ({
  country,
  onCountrySaved,
  savedRecordings,
  savedVoicemail,
}: {
  country: string;
  onCountrySaved: (country: string) => void;
  savedRecordings: boolean;
  savedVoicemail: boolean;
}) => {
  const { t } = useTranslate();
  const locale = useLocale();
  const { save, saving } = useSave();
  const [code, setCode] = useState(country);
  const isWrong = code.length > 0 && !countryName(code);

  return (
    <Section.Root>
      <Section.Header
        title={t('Calls')}
        description={t('The country is for numbers without a calling code. A trunk of another country can have its own, see Contexts.')}
      />
      <div style={column(themeCssVariables.spacing[4])}>
        <Field.Root invalid={isWrong}>
          <Field.Label>{t('Country')}</Field.Label>
          <div style={row}>
            <Input
              style={{ flex: 1 }}
              autoComplete="off"
              maxLength={2}
              placeholder="KZ"
              value={code}
              onValueChange={(value) => setCode(value.trim().toUpperCase())}
            />
            <Button
              loading={saving}
              disabled={saving || isWrong || code === country}
              onClick={async () => {
                if (await save(COUNTRY_KEY, code)) onCountrySaved(code);
              }}
            >
              {t('Save')}
            </Button>
          </div>
          {isWrong ? (
            <Field.Error match>{t('Two letters of a country, such as KZ')}</Field.Error>
          ) : (
            <Field.Description>{countryName(code, locale) ?? t('Two letters of a country, such as KZ')}</Field.Description>
          )}
        </Field.Root>
        <SettingSwitch setting={RECORDINGS_KEY} saved={savedRecordings} label={t('Attach call recordings')} />
        <SettingSwitch
          setting={VOICEMAIL_KEY}
          saved={savedVoicemail}
          label={t('Show calls with a voicemail message as voicemail, not as missed')}
        />
      </div>
    </Section.Root>
  );
};

const isWebAddress = (text: string) => /^https?:\/\/[^\s/?#]+[^\s?#]*$/i.test(text);

const ClickToCallSection = ({
  savedAddress,
  savedFormat,
  country,
}: {
  savedAddress: string;
  savedFormat: string;
  country: string;
}) => {
  const { t } = useTranslate();
  const { save, saving } = useSave();
  const [address, setAddress] = useState(savedAddress);
  const [saved, setSaved] = useState(savedAddress);
  const [format, setFormat] = useState(savedFormat);
  const [checking, setChecking] = useState(false);
  const [result, setResult] = useState<AgentAnswer>();
  const isChanged = address !== saved;
  const isWrong = address.length > 0 && !isWebAddress(address);
  const formats = [
    { value: DIAL_FORMAT.plus, label: t('With a plus: {example}', { example: '+77012345678' }) },
    { value: DIAL_FORMAT.digits, label: t('Digits only: {example}', { example: '77012345678' }) },
    { value: DIAL_FORMAT.local, label: t('As dialed inside the country: {example}', { example: '87012345678' }) },
  ];

  const check = async () => {
    setChecking(true);
    setResult(undefined);
    try {
      setResult(await new RestApiClient().post<AgentAnswer>('/s/asterisk/check', {}));
    } catch {
      void enqueueSnackbar({ message: t('Could not check the connection. Try again.'), variant: 'error' });
    } finally {
      setChecking(false);
    }
  };

  const saveAndCheck = async () => {
    if (isChanged) {
      const value = address.replace(/\/+$/, '');
      if (!(await save(AGENT_URL_KEY, value))) return;
      setAddress(value);
      setSaved(value);
    }
    if (address) await check();
  };

  const changeFormat = async (value: string) => {
    setFormat(value);
    if (!(await save(DIAL_FORMAT_KEY, value))) setFormat(format);
  };

  return (
    <Section.Root>
      <Section.Header
        title={t('Click-to-call')}
        description={t('Members call from the Asterisk page and from the "Phone calls" tab of a person. Their own phone rings first, and the PBX calls the client once they have picked up.')}
      />
      <div style={column(themeCssVariables.spacing[4])}>
        <Field.Root invalid={isWrong}>
          <Field.Label>{t('Address of the agent')}</Field.Label>
          <div style={row}>
            <Input
              style={{ flex: 1 }}
              autoComplete="off"
              placeholder="https://pbx.example.com:8443"
              value={address}
              onValueChange={(value) => {
                setAddress(value.trim());
                setResult(undefined);
              }}
            />
            <Button
              loading={saving || checking}
              disabled={saving || checking || isWrong || (!isChanged && !address)}
              onClick={() => void saveAndCheck()}
            >
              {isChanged ? t('Save') : t('Check')}
            </Button>
          </div>
          {isWrong ? (
            <Field.Error match>{t('The address begins with https:// or http://')}</Field.Error>
          ) : (
            <Field.Description>
              {t('Twenty must reach the port that "listen" sets in config.ini of the agent. Leave empty to switch click-to-call off.')}
            </Field.Description>
          )}
        </Field.Root>
        {result && (
          <InlineBanner color={result.problem ? 'red' : 'blue'}>
            <Text>{result.problem ? describeProblem(t, result.problem) : t('Twenty reaches the agent, and the agent may place calls.')}</Text>
          </InlineBanner>
        )}
        <div style={column(themeCssVariables.spacing[2])}>
          <Text id="dial-format" weight="medium" color="primary">
            {t('How the PBX expects the number of a client')}
          </Text>
          <RadioGroup
            aria-labelledby="dial-format"
            value={format}
            disabled={saving}
            onValueChange={(value) => void changeFormat(value as string)}
            style={column(themeCssVariables.spacing[2])}
          >
            {formats.map(({ value, label }) => (
              <label key={value} style={row}>
                <Radio value={value} />
                <Text>{label}</Text>
              </label>
            ))}
          </RadioGroup>
          {format === DIAL_FORMAT.local && !country && (
            <Text size="sm" color="tertiary">
              {t('Enter the country in the Calls section, otherwise numbers go as digits only.')}
            </Text>
          )}
        </div>
      </div>
    </Section.Root>
  );
};

const ContactsSection = ({ savedPolicy }: { savedPolicy: string }) => {
  const { t } = useTranslate();
  const { save, saving } = useSave();
  const [policy, setPolicy] = useState(savedPolicy);
  const options = [
    { value: CONTACT_CREATION.all, label: t('Incoming and outgoing calls') },
    { value: CONTACT_CREATION.outgoing, label: t('Outgoing calls') },
    { value: CONTACT_CREATION.never, label: t('Never') },
  ];

  const change = async (value: string) => {
    setPolicy(value);
    if (!(await save(CONTACT_CREATION_KEY, value))) setPolicy(policy);
  };

  return (
    <Section.Root>
      <Section.Header title={t('Contacts')} description={t('Calls are always linked to people who are already in Twenty.')} />
      <Text id="contact-creation" weight="medium" color="primary">
        {t('Create a contact for a new number')}
      </Text>
      <RadioGroup
        aria-labelledby="contact-creation"
        value={policy}
        disabled={saving}
        onValueChange={(value) => void change(value as string)}
        style={{ ...column(themeCssVariables.spacing[2]), marginTop: themeCssVariables.spacing[2] }}
      >
        {options.map(({ value, label }) => (
          <label key={value} style={row}>
            <Radio value={value} />
            <Text>{label}</Text>
          </label>
        ))}
      </RadioGroup>
    </Section.Root>
  );
};

const ExtensionsSection = ({ members, saved }: { members: Member[]; saved: Extensions }) => {
  const { t } = useTranslate();
  const { save, saving } = useSave();
  const [texts, setTexts] = useState<Record<string, string>>(() =>
    Object.fromEntries(members.map(({ id }) => [id, (saved[id] ?? []).join(', ')])),
  );
  const [isChanged, setIsChanged] = useState(false);

  // Members who left the workspace are not listed, so saving frees their extensions.
  const extensions: Extensions = Object.fromEntries(
    members.map(({ id }) => [id, splitExtensions(texts[id])] as const).filter(([, list]) => list.length > 0),
  );
  const problems = members.map(({ id }) => findSharedExtension(extensions, id));
  const nameOf = (memberId: string) => members.find(({ id }) => id === memberId)?.name ?? '';

  return (
    <Section.Root>
      <Section.Header
        title={t('Extensions')}
        description={t('Who answered or placed a call. Separate several extensions with commas, the main one first.')}
      />
      <Card.Root fullWidth>
        {members.map(({ id, name, avatarUrl }, index) => {
          const problem = problems[index];
          return (
            <Card.Content key={id} divider={index < members.length - 1}>
              <Field.Root invalid={Boolean(problem)}>
                <div style={row}>
                  <Avatar src={avatarUrl ?? undefined} name={name} colorSeed={id} size="md" shape="circle" />
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <OverflowingTextWithTooltip text={name} />
                  </div>
                  <div style={{ width: '40%' }}>
                    <Input
                      aria-label={t('Extensions of {name}', { name })}
                      autoComplete="off"
                      placeholder="101"
                      value={texts[id]}
                      onValueChange={(value) => {
                        setTexts((current) => ({ ...current, [id]: value }));
                        setIsChanged(true);
                      }}
                    />
                  </div>
                </div>
                {problem && (
                  <Field.Error match>
                    {t('{extension} also belongs to {name}', {
                      extension: problem.extension,
                      name: nameOf(problem.otherMemberId),
                    })}
                  </Field.Error>
                )}
              </Field.Root>
            </Card.Content>
          );
        })}
      </Card.Root>
      <div style={{ marginTop: themeCssVariables.spacing[3] }}>
        <Button
          variant="solid"
          color="accent"
          loading={saving}
          disabled={saving || !isChanged || problems.some(Boolean)}
          onClick={async () => {
            if (await save(EXTENSIONS_KEY, JSON.stringify(extensions))) setIsChanged(false);
          }}
        >
          {t('Save extensions')}
        </Button>
      </div>
    </Section.Root>
  );
};

const Settings = () => {
  const { t } = useTranslate();
  const colorScheme = useColorScheme();
  const [data, setData] = useState<{ variables: Record<string, string>; members: Member[]; extensions: Extensions }>();
  const [country, setCountry] = useState('');
  const [hasFailed, setHasFailed] = useState(false);

  useEffect(() => {
    let isActive = true;
    Promise.all([loadVariables(), loadMembers()])
      .then(([variables, members]) => {
        if (!isActive) return;
        setCountry(variables[COUNTRY_KEY] ?? '');
        setData({ variables, members, extensions: parseExtensions(variables[EXTENSIONS_KEY]) });
      })
      .catch(() => {
        if (isActive) setHasFailed(true);
      });
    return () => {
      isActive = false;
    };
  }, []);

  return (
    <ThemeProvider colorScheme={colorScheme} theme={colorScheme === 'dark' ? THEME_DARK : THEME_LIGHT}>
      <div style={column(themeCssVariables.spacing[8])}>
        {hasFailed && (
          <InlineBanner color="red">
            <Text>{t('Could not load the settings. Reload the page.')}</Text>
          </InlineBanner>
        )}
        {data && (
          <>
            <ConnectionSection isSecretSaved={Boolean(data.variables[SECRET_KEY])} />
            <ContextsSection
              saved={parseChoices(data.variables[CONTEXTS_KEY])}
              savedFound={parseFound(data.variables[FOUND_CONTEXTS_KEY])}
              country={country}
            />
            <ExtensionsSection members={data.members} saved={data.extensions} />
            <CallsSection
              country={country}
              onCountrySaved={setCountry}
              savedRecordings={data.variables[RECORDINGS_KEY] !== 'false'}
              savedVoicemail={data.variables[VOICEMAIL_KEY] !== 'false'}
            />
            <ClickToCallSection
              savedAddress={data.variables[AGENT_URL_KEY] ?? ''}
              savedFormat={data.variables[DIAL_FORMAT_KEY] || DIAL_FORMAT.plus}
              country={country}
            />
            <ContactsSection savedPolicy={data.variables[CONTACT_CREATION_KEY] || CONTACT_CREATION.outgoing} />
          </>
        )}
      </div>
    </ThemeProvider>
  );
};

export default defineFrontComponent({
  universalIdentifier: SETTINGS_COMPONENT_UNIVERSAL_IDENTIFIER,
  name: 'asterisk-settings',
  description: 'Connection of the agent, contexts of the PBX, extensions of the members, click-to-call and how calls are saved.',
  component: Settings,
});

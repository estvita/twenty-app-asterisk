import { CONTACT_CREATION, CONTACT_CREATION_KEY, EXTENSIONS_KEY } from 'src/constants/settings';
import { type CallReport } from 'src/lib/call-report';
import { findMemberId, parseExtensions } from 'src/lib/extensions';
import { findOrCreatePerson, type Person } from 'src/lib/people';
import { parsePhone } from 'src/lib/phone';
import { client, createMissing, findSaved, nodesOf } from 'src/lib/records';
import { stableId } from 'src/lib/stable-id';

const MAX_OPPORTUNITIES = 100;

const canCreatePerson = ({ direction }: CallReport) => {
  const policy = process.env[CONTACT_CREATION_KEY];
  if (policy === CONTACT_CREATION.never) return false;
  return policy === CONTACT_CREATION.all || direction === 'OUTBOUND';
};

const findMember = async (extension: string | undefined) => {
  const id = extension && findMemberId(parseExtensions(process.env[EXTENSIONS_KEY]), extension);
  if (!id) return undefined;
  const { workspaceMembers } = await client().query({
    workspaceMembers: {
      __args: { filter: { id: { eq: id } }, first: 1 },
      edges: { node: { id: true, name: { firstName: true, lastName: true } } },
    },
  });
  // A member who left the workspace may still be in the settings.
  const [member] = nodesOf<{ id: string; name?: { firstName?: string; lastName?: string } }>(workspaceMembers, 'members');
  return member && { id: member.id, name: `${member.name?.firstName ?? ''} ${member.name?.lastName ?? ''}`.trim() };
};

// What the call is shown on: the person, their company and the opportunities where they are the contact.
const targetsOf = async (person: Person) => {
  const { opportunities } = await client().query({
    opportunities: {
      __args: { filter: { pointOfContactId: { eq: person.id } }, first: MAX_OPPORTUNITIES },
      edges: { node: { id: true } },
    },
  });
  return [
    { targetPersonId: person.id },
    ...(person.companyId ? [{ targetCompanyId: person.companyId }] : []),
    ...nodesOf<{ id: string }>(opportunities, 'opportunities').map(({ id }) => ({ targetOpportunityId: id })),
  ];
};

const callTitle = ({ direction }: CallReport, client: string, line: string | undefined) =>
  direction === 'OUTBOUND' ? `Call to ${client}` : `Call from ${client}${line ? ` to ${line}` : ''}`;

// The country is for numbers without a calling code.
export const logCall = async (report: CallReport & { country?: string }) => {
  const callId = stableId(`call:${report.id}`);
  const [saved] = await findSaved('calls', [callId]);
  if (saved?.deletedAt) return;

  const phone = parsePhone(report.number, report.country);
  const [person, member] = await Promise.all([
    phone &&
      findOrCreatePerson({
        phone,
        dialled: report.number,
        country: report.country,
        canCreate: canCreatePerson(report),
      }),
    findMember(report.extension),
  ]);
  const clientNumber = phone?.number ?? report.number;
  const line = report.line && (parsePhone(report.line, report.country)?.number ?? report.line);

  if (!saved) {
    await createMissing('calls', [
      {
        id: callId,
        title: callTitle(report, person?.name || clientNumber || 'a hidden number', line),
        direction: report.direction,
        status: report.status,
        startedAt: report.startedAt,
        answeredAt: report.answeredAt ?? null,
        endedAt: report.endedAt,
        externalId: report.id,
        applicationId: process.env.APPLICATION_ID,
      },
    ]);
  }

  const clientSide = {
    handle: clientNumber || null,
    displayName: person?.name || null,
    personId: person?.id ?? null,
    workspaceMemberId: null,
  };
  const companySide = {
    // Twenty shows the handle as the participant's name, so it tells who talked rather than the company number.
    handle: member?.name ? `${member.name} (${report.extension})` : report.extension || line || null,
    displayName: member?.name || (report.extension ? `Extension ${report.extension}` : null),
    personId: null,
    workspaceMemberId: member?.id ?? null,
  };
  const [from, to] = report.direction === 'INBOUND' ? [clientSide, companySide] : [companySide, clientSide];
  await createMissing('callParticipants', [
    { id: stableId(`participant:${report.id}:FROM`), callId, role: 'FROM', ...from },
    { id: stableId(`participant:${report.id}:TO`), callId, role: 'TO', ...to },
  ]);

  if (person) {
    await createMissing(
      'callTargets',
      (await targetsOf(person)).map((target) => ({
        id: stableId(`target:${report.id}:${Object.values(target)[0]}`),
        callId,
        ...target,
        isAutomaticallyAssigned: true,
        isManuallyAssigned: false,
      })),
    );
  }
};

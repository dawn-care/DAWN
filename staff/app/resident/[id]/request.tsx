/**
 * S6 (bottom half) · Ask the caregiver for a video
 *
 * The mockup sent this request to family members directly. Per the team's
 * decision it goes to the caregiver instead, who then reaches out to family —
 * so there is no recipient picker here, only the topic and the message.
 *
 * The topics are the situations staff pick on the resident screen (the same
 * ones the caregiver tags media with), plus "Something else". "Asking for
 * someone" can name one of the resident's family members. A typed message is
 * optional. The screen opens on the situation, and family member, staff came
 * from (?situation= and ?folderId=).
 *
 * Sending saves a video request on the server (POST /video-requests), which the
 * caregiver sees as a notification.
 */

import { useEffect, useState } from 'react';
import { ActivityIndicator, Pressable, ScrollView, Text, TextInput, View } from 'react-native';
import { router, useLocalSearchParams } from 'expo-router';
import { Ionicons } from '@expo/vector-icons';

import { SITUATIONS } from '../../../data/mock';
import { askForVideo, getFamilyFolders, getResident, MAX_MESSAGE_LENGTH, VIDEO_TOPICS } from '../../../data/server';
import type { VideoTopic } from '../../../data/server';
import type { FamilyFolder, Resident } from '../../../data/types';
import { logEvent } from '../../../lib/log';
import { useThemeColors } from '../../../lib/theme';

/** The resident screen's situations, in its order and wording, then "Something else". */
const TOPICS: { id: VideoTopic; label: string }[] = [
  ...SITUATIONS.map((s) => ({ id: s.id, label: s.label })),
  { id: 'something_else', label: 'Something else' },
];

const isTopic = (value: string | undefined): value is VideoTopic =>
  VIDEO_TOPICS.includes(value as VideoTopic);

/** Facility name is a placeholder until staff accounts carry one. */
const FACILITY = "St. Ann's";

function Chip({ label, selected, onPress }: { label: string; selected: boolean; onPress: () => void }) {
  return (
    <Pressable
      onPress={onPress}
      accessibilityRole="radio"
      accessibilityState={{ selected }}
      className={`mb-3 mr-3 rounded-full border px-5 py-3 active:opacity-70 ${
        selected ? 'border-accent bg-accent' : 'border-border bg-surface'
      }`}
    >
      <Text className={`text-base font-semibold ${selected ? 'text-on-accent' : 'text-ink'}`}>
        {label}
      </Text>
    </Pressable>
  );
}

export default function RequestScreen() {
  const { id, situation, folderId } = useLocalSearchParams<{
    id: string;
    situation?: string;
    folderId?: string;
  }>();
  const residentId = Number(id);
  const colors = useThemeColors();

  const [resident, setResident] = useState<Resident | null>(null);
  const [family, setFamily] = useState<FamilyFolder[]>([]);
  // Coming from a family member's clips means they were asking for that person
  const [topic, setTopic] = useState<VideoTopic>(
    folderId ? 'asking_for_someone' : isTopic(situation) ? situation : TOPICS[0].id,
  );
  const [personId, setPersonId] = useState<number | null>(folderId ? Number(folderId) : null);
  const [message, setMessage] = useState('');
  const [sending, setSending] = useState(false);
  const [failed, setFailed] = useState(false);
  const [sent, setSent] = useState(false);

  useEffect(() => {
    getResident(residentId).then((r) => setResident(r ?? null));
    // Without the family list, staff can still name the person in the message
    getFamilyFolders(residentId).then(setFamily).catch(() => setFamily([]));
  }, [residentId]);

  if (!resident) return <ActivityIndicator className="mt-10" />;

  const firstName = resident.name.split(' ')[0];
  const topicLabel = TOPICS.find((t) => t.id === topic)?.label ?? '';
  const person = topic === 'asking_for_someone' ? family.find((f) => f.id === personId) : undefined;
  const heading = person ? `Asking for ${person.name}` : topicLabel;
  const typed = message.trim();

  const send = async () => {
    setSending(true);
    setFailed(false);
    try {
      await askForVideo(residentId, {
        topic,
        familyMemberId: person?.id,
        message: typed || undefined,
      });
      logEvent({ type: 'caregiver_request_sent', residentId, topic });
      setSent(true);
    } catch {
      setFailed(true);
    } finally {
      setSending(false);
    }
  };

  if (sent) {
    return (
      <ScrollView className="flex-1 bg-page" contentContainerClassName="p-4">
        <View className="mt-6 rounded-2xl bg-status-green-bg p-5">
          <Ionicons name="checkmark-circle" size={32} color={colors.statusGreenText} />
          <Text className="mt-2 text-xl font-bold text-status-green-text">
            Request sent
          </Text>
          <Text className="mt-1 text-base text-status-green-text">
            {firstName}&apos;s caregiver has been asked for a video ({heading.toLowerCase()}).
            They will reach out to the family.
          </Text>
        </View>

        <Pressable
          onPress={() => router.dismissTo(`/resident/${residentId}`)}
          className="mt-5 items-center rounded-xl bg-accent py-4 active:opacity-80"
        >
          <Text className="text-lg font-semibold text-on-accent">Done</Text>
        </Pressable>
      </ScrollView>
    );
  }

  return (
    <ScrollView
      className="flex-1 bg-page"
      contentContainerClassName="p-4 pb-10"
      keyboardShouldPersistTaps="handled"
    >
      <Text className="mb-1 text-3xl font-bold text-ink">
        Ask for a video
      </Text>
      <Text className="mb-6 text-base text-ink-muted">
        This goes to {firstName}&apos;s caregiver, who will ask the family.
      </Text>

      <Text className="mb-3 text-lg font-semibold text-ink">
        What&apos;s happening?
      </Text>

      <View className="mb-3 flex-row flex-wrap" accessibilityRole="radiogroup">
        {TOPICS.map((t) => (
          <Chip key={t.id} label={t.label} selected={t.id === topic} onPress={() => setTopic(t.id)} />
        ))}
      </View>

      {topic === 'asking_for_someone' && family.length > 0 && (
        <>
          <Text className="mb-3 text-lg font-semibold text-ink">
            Who are they asking for?
          </Text>
          <View className="mb-3 flex-row flex-wrap" accessibilityRole="radiogroup">
            {family.map((f) => (
              <Chip
                key={f.id}
                label={f.relationship ? `${f.name} (${f.relationship})` : f.name}
                selected={f.id === personId}
                onPress={() => setPersonId(f.id)}
              />
            ))}
            <Chip label="Someone else" selected={personId === null} onPress={() => setPersonId(null)} />
          </View>
        </>
      )}

      <Text className="mb-1 mt-3 text-lg font-semibold text-ink">
        Add a note (optional)
      </Text>
      <Text className="mb-3 text-base text-ink-muted">
        What they&apos;re saying, or what would help.
      </Text>
      <TextInput
        value={message}
        onChangeText={setMessage}
        multiline
        maxLength={MAX_MESSAGE_LENGTH}
        placeholder={
          topic === 'asking_for_someone' && !person
            ? 'Who they are asking for, and what they are saying'
            : `e.g. ${firstName} has asked several times since lunch`
        }
        placeholderTextColor={colors.placeholder}
        accessibilityLabel="Note for the caregiver"
        className="min-h-24 rounded-xl border border-border bg-surface p-3 text-base text-ink"
        style={{ textAlignVertical: 'top' }}
      />
      <Text className="mt-1 self-end text-sm text-ink-muted">
        {message.length}/{MAX_MESSAGE_LENGTH}
      </Text>

      <Text className="mb-3 mt-4 text-lg font-semibold text-ink">
        They&apos;ll receive
      </Text>

      <View className="rounded-2xl bg-surface-raised p-4">
        <Text className="text-base font-semibold text-ink">{heading}</Text>
        <Text className="mt-1 text-base leading-6 text-ink">
          Staff at {FACILITY} asked for a short video for {resident.name}.
        </Text>
        {typed !== '' && (
          <Text className="mt-2 text-base italic leading-6 text-ink">&quot;{typed}&quot;</Text>
        )}
      </View>

      {failed && (
        <View className="mt-6 rounded-2xl bg-status-red-bg p-4">
          <Text className="text-base font-semibold text-status-red-text">
            Couldn&apos;t send the request
          </Text>
          <Text className="mt-1 text-base text-status-red-text">
            Check that the server is running and this device is on the same
            network, then try again.
          </Text>
        </View>
      )}

      <Pressable
        onPress={send}
        disabled={sending}
        accessibilityState={{ busy: sending, disabled: sending }}
        className={`mt-6 items-center rounded-xl bg-accent py-4 active:opacity-80 ${sending ? 'opacity-60' : ''}`}
      >
        {sending ? (
          <ActivityIndicator color={colors.onAccent} />
        ) : (
          <Text className="text-lg font-semibold text-on-accent">
            Send request
          </Text>
        )}
      </Pressable>
    </ScrollView>
  );
}

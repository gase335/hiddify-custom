import 'package:flutter/material.dart';
import 'package:gap/gap.dart';
import 'package:go_router/go_router.dart';
import 'package:hiddify/core/localization/translations.dart';
import 'package:hiddify/features/profile/model/profile_entity.dart';
import 'package:hiddify/features/profile/overview/profiles_notifier.dart';
import 'package:hiddify/features/settings/data/config_option_repository.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';

class SubscriptionPoolCard extends HookConsumerWidget {
  const SubscriptionPoolCard({super.key, required this.profiles});

  final List<ProfileEntity> profiles;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final t = ref.watch(translationsProvider).requireValue;
    final text = t.pages.profiles.pool;
    final theme = Theme.of(context);

    final enabled = ref.watch(ConfigOptions.poolEnabled);
    final id1 = ref.watch(ConfigOptions.poolProfile1Id);
    final id2 = ref.watch(ConfigOptions.poolProfile2Id);
    final id3 = ref.watch(ConfigOptions.poolProfile3Id);
    final failoverMs = ref.watch(ConfigOptions.poolFailoverTimeoutMs);
    final probeSec = ref.watch(ConfigOptions.poolProbeIntervalSec);

    ProfileEntity? findProfile(String id) {
      if (id.isEmpty) return null;
      for (final p in profiles) {
        if (p.id == id) return p;
      }
      return null;
    }

    Future<void> autoFillSlots() async {
      if (profiles.isNotEmpty) {
        await ref.read(ConfigOptions.poolProfile1Id.notifier).update(profiles[0].id);
      }
      if (profiles.length > 1) {
        await ref.read(ConfigOptions.poolProfile2Id.notifier).update(profiles[1].id);
      }
      if (profiles.length > 2) {
        await ref.read(ConfigOptions.poolProfile3Id.notifier).update(profiles[2].id);
      }
    }

    Future<void> toggleEnabled(bool value) async {
      if (value && id1.isEmpty && id2.isEmpty && id3.isEmpty && profiles.isNotEmpty) {
        await autoFillSlots();
      }
      await ref.read(ConfigOptions.poolEnabled.notifier).update(value);
    }

    Future<void> pickSlot(
      String title,
      String currentId,
      StateNotifierProvider<dynamic, String> pref,
    ) async {
      final selected = await showDialog<String>(
        context: context,
        builder: (dialogContext) => AlertDialog(
          title: Text(title),
          content: SizedBox(
            width: 360,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  ListTile(
                    leading: const Icon(Icons.block_rounded),
                    title: Text(text.notSelected),
                    selected: currentId.isEmpty,
                    onTap: () => Navigator.of(dialogContext).pop(''),
                  ),
                  const Divider(height: 8),
                  for (final p in profiles)
                    ListTile(
                      leading: Icon(
                        p.id == currentId ? Icons.check_circle_rounded : Icons.cloud_queue_rounded,
                        color: p.id == currentId ? theme.colorScheme.primary : null,
                      ),
                      title: Text(p.name, maxLines: 1, overflow: TextOverflow.ellipsis),
                      selected: p.id == currentId,
                      onTap: () => Navigator.of(dialogContext).pop(p.id),
                    ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: Text(MaterialLocalizations.of(context).cancelButtonLabel),
            ),
          ],
        ),
      );
      if (selected == null) return;
      await (ref.read(pref.notifier) as dynamic).update(selected);
    }

    final p1 = findProfile(id1);
    final p2 = findProfile(id2);
    final p3 = findProfile(id3);

    return Card(
      margin: EdgeInsets.zero,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: BorderSide(
          color: enabled ? theme.colorScheme.primary : theme.colorScheme.outlineVariant,
          width: enabled ? 1.5 : 1,
        ),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 8),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            SwitchListTile.adaptive(
              secondary: Icon(
                Icons.hub_rounded,
                color: enabled ? theme.colorScheme.primary : theme.colorScheme.onSurfaceVariant,
              ),
              title: Text(text.title, style: theme.textTheme.titleMedium),
              subtitle: Text(text.subtitle),
              value: enabled,
              onChanged: toggleEnabled,
            ),
            if (enabled) ...[
              if (profiles.length < 2)
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
                  child: Text(
                    text.needProfiles,
                    style: theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.error),
                  ),
                ),
              _PoolSlotTile(
                badge: '1',
                title: text.slot1,
                profileName: p1?.name ?? text.notSelected,
                isSet: p1 != null,
                onTap: () => pickSlot(text.slot1, id1, ConfigOptions.poolProfile1Id),
              ),
              _PoolSlotTile(
                badge: '2',
                title: text.slot2,
                profileName: p2?.name ?? text.notSelected,
                isSet: p2 != null,
                onTap: () => pickSlot(text.slot2, id2, ConfigOptions.poolProfile2Id),
              ),
              _PoolSlotTile(
                badge: '3',
                title: text.slot3,
                profileName: p3?.name ?? text.notSelected,
                isSet: p3 != null,
                onTap: () => pickSlot(text.slot3, id3, ConfigOptions.poolProfile3Id),
              ),
              if (profiles.length >= 2)
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
                  child: Align(
                    alignment: AlignmentDirectional.centerEnd,
                    child: TextButton.icon(
                      onPressed: autoFillSlots,
                      icon: const Icon(Icons.auto_fix_high_rounded, size: 18),
                      label: Text(text.autoFill),
                    ),
                  ),
                ),
              const Divider(height: 12),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '${text.failoverTimeout}: ${_formatMs(failoverMs)}',
                      style: theme.textTheme.labelMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                    ),
                    const Gap(6),
                    Wrap(
                      spacing: 8,
                      runSpacing: 6,
                      children: [
                        for (final ms in [500, 1000, 1500, 2000, 3000])
                          ChoiceChip(
                            label: Text(_formatMs(ms)),
                            selected: failoverMs == ms,
                            onSelected: (_) => ref.read(ConfigOptions.poolFailoverTimeoutMs.notifier).update(ms),
                          ),
                      ],
                    ),
                    const Gap(10),
                    Text(
                      '${text.probeInterval}: ${probeSec}s',
                      style: theme.textTheme.labelMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                    ),
                    const Gap(6),
                    Wrap(
                      spacing: 8,
                      runSpacing: 6,
                      children: [
                        for (final sec in [5, 10, 20, 30])
                          ChoiceChip(
                            label: Text('${sec}s'),
                            selected: probeSec == sec,
                            onSelected: (_) => ref.read(ConfigOptions.poolProbeIntervalSec.notifier).update(sec),
                          ),
                      ],
                    ),
                  ],
                ),
              ),
              const Gap(6),
            ],
          ],
        ),
      ),
    );
  }

  static String _formatMs(int ms) => ms >= 1000 && ms % 1000 == 0
      ? '${ms ~/ 1000}s'
      : ms >= 1000
      ? '${(ms / 1000).toStringAsFixed(1)}s'
      : '${ms}ms';
}

class _PoolSlotTile extends StatelessWidget {
  const _PoolSlotTile({
    required this.badge,
    required this.title,
    required this.profileName,
    required this.isSet,
    required this.onTap,
  });

  final String badge;
  final String title;
  final String profileName;
  final bool isSet;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return ListTile(
      dense: true,
      leading: CircleAvatar(
        radius: 14,
        backgroundColor: isSet ? theme.colorScheme.primaryContainer : theme.colorScheme.surfaceContainerHighest,
        child: Text(
          badge,
          style: theme.textTheme.labelMedium?.copyWith(
            color: isSet ? theme.colorScheme.onPrimaryContainer : theme.colorScheme.onSurfaceVariant,
            fontWeight: FontWeight.w700,
          ),
        ),
      ),
      title: Text(title),
      subtitle: Text(
        profileName,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(color: isSet ? theme.colorScheme.primary : theme.colorScheme.onSurfaceVariant),
      ),
      trailing: const Icon(Icons.chevron_right_rounded),
      onTap: onTap,
    );
  }
}

/// Compact indicator on HomePage whenever the 3-subscription pool is enabled.
class SubscriptionPoolBanner extends HookConsumerWidget {
  const SubscriptionPoolBanner({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final enabled = ref.watch(ConfigOptions.poolEnabled);
    if (!enabled) return const SizedBox.shrink();

    final t = ref.watch(translationsProvider).requireValue;
    final text = t.pages.profiles.pool;
    final theme = Theme.of(context);
    final profiles = ref.watch(profilesNotifierProvider).valueOrNull ?? const <ProfileEntity>[];
    final ids = [
      ref.watch(ConfigOptions.poolProfile1Id),
      ref.watch(ConfigOptions.poolProfile2Id),
      ref.watch(ConfigOptions.poolProfile3Id),
    ];
    final names = <String>[];
    for (final id in ids) {
      if (id.isEmpty) continue;
      final match = profiles.where((p) => p.id == id).firstOrNull;
      if (match != null) names.add(match.name);
    }
    final failoverMs = ref.watch(ConfigOptions.poolFailoverTimeoutMs);
    final timeoutLabel = SubscriptionPoolCard._formatMs(failoverMs);

    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
      child: Material(
        color: theme.colorScheme.primaryContainer.withValues(alpha: 0.55),
        borderRadius: BorderRadius.circular(12),
        child: InkWell(
          borderRadius: BorderRadius.circular(12),
          onTap: () => context.goNamed('profiles'),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
            child: Row(
              children: [
                Icon(Icons.hub_rounded, size: 18, color: theme.colorScheme.primary),
                const Gap(8),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        '${text.activeBanner} $timeoutLabel (${names.length}/3)',
                        style: theme.textTheme.labelMedium?.copyWith(
                          color: theme.colorScheme.primary,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      if (names.isNotEmpty)
                        Text(
                          names.join(' → '),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                        ),
                    ],
                  ),
                ),
                Icon(Icons.tune_rounded, size: 16, color: theme.colorScheme.primary),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

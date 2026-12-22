import 'package:flutter/foundation.dart';
import 'package:hiddify/core/app_info/app_info_provider.dart';
import 'package:hiddify/core/http_client/dio_http_client.dart';
import 'package:hiddify/features/settings/data/config_option_repository.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:riverpod_annotation/riverpod_annotation.dart';

part 'http_client_provider.g.dart';

@Riverpod(keepAlive: true)
DioHttpClient httpClient(Ref ref) {
  final client = DioHttpClient(
    timeout: const Duration(seconds: 15),
    userAgent: ref.watch(appInfoProvider).requireValue.userAgent,
    debug: kDebugMode,
  );

  ref.listen(ConfigOptions.mixedPort, (_, next) => client.setProxyPort(next), fireImmediately: true);
  // the local port asks for credentials only while the user has it ask (local-proxy-auth)
  void setSecret() {
    final auth = ref.read(ConfigOptions.localProxyAuth);
    client.username = auth ? ref.read(ConfigOptions.lanSharingUsername) : "";
    client.secret = auth ? ref.read(ConfigOptions.lanSharingPassword) : "";
  }
  ref.listen(ConfigOptions.localProxyAuth, (_, _) => setSecret());
  ref.listen(ConfigOptions.lanSharingUsername, (_, _) => setSecret());
  ref.listen(ConfigOptions.lanSharingPassword, (_, _) => setSecret());
  setSecret();
  return client;
}

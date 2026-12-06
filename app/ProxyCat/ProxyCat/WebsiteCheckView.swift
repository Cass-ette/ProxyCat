import SwiftUI

struct WebsiteCheckView: View {
    @ObservedObject var viewModel: StatusViewModel
    @State private var address = ""
    @State private var showingEvidence = false
    @State private var confirmGlobal = false
    @State private var webDAV = false

    private var isWebDAVAddress: Bool {
        let input = address.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return ["webdav://", "webdavs://", "dav://", "davs://"].contains { input.hasPrefix($0) }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                Text("连接打不开？").font(.title2.weight(.semibold))
                Picker("检测类型", selection: $webDAV) {
                    Text("网站").tag(false)
                    Text("WebDAV").tag(true)
                }
                .pickerStyle(.segmented)
                .disabled(viewModel.isCheckingWebsite || viewModel.isRecoveringWebsite)
                HStack(spacing: 10) {
                    TextField(webDAV ? "http://nas.local:5005/dav" : "https://example.com", text: $address)
                        .textFieldStyle(RoundedBorderTextFieldStyle())
                        .disableAutocorrection(true)
                        .onSubmit { check() }
                    Button(viewModel.isCheckingWebsite ? "检测中…" : "检测", action: check)
                        .disabled(address.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || viewModel.isCheckingWebsite || viewModel.isRecoveringWebsite)
                        .keyboardShortcut(.defaultAction)
                }
                if viewModel.isCheckingWebsite {
                    HStack { ProgressView().scaleEffect(0.7); Text(webDAV ? "正在检查 WebDAV…" : "正在访问，最多约 18 秒…") }
                        .font(.callout).foregroundColor(.secondary)
                }
                if let error = viewModel.websiteCheckError {
                    Text(error).foregroundColor(.orange).textSelection(.enabled)
                }
                if let result = viewModel.websiteResult, result.isWebDAVProbe == webDAV {
                    VStack(alignment: .leading, spacing: 10) {
                        Text(result.host).font(.headline).textSelection(.enabled)
                        Text(result.summary).fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
                        Text("检测于 \(checkTime(result.observedAt)) · 用时 \(String(format: "%.1f", Double(result.elapsedMS) / 1000)) 秒")
                            .font(.caption).foregroundColor(.secondary)
                    }
                    .padding(14).frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.secondary.opacity(0.08)).cornerRadius(8)

                    if result.isWebDAVProbe {
                        if viewModel.websiteResultIsCurrent, let apps = result.proxyApps, !apps.isEmpty {
                            Text("检测时仍通过本地代理连接到此地址的应用：\(apps.joined(separator: "、"))。")
                                .font(.callout)
                        }
                        Text("本次检测不使用系统 HTTP 代理，仍受当前 TUN 和网络设置影响。如果这里能连，但客户端连不上，请检查客户端自己的代理和登录设置。")
                            .font(.caption).foregroundColor(.secondary)
                    } else {
                        if viewModel.websiteResultIsCurrent, result.route != "unknown", result.route != "reject" {
                            Menu {
                                Button("此网站总是走代理") { Task { await viewModel.setWebsitePreference(host: result.host, route: "proxy") } }
                                Button("此网站总是直连") { Task { await viewModel.setWebsitePreference(host: result.host, route: "direct") } }
                                if viewModel.websitePreference(for: result.host) != nil {
                                    Divider()
                                    Button("恢复订阅默认") { Task { await viewModel.removeWebsitePreference(host: result.host) } }
                                }
                            } label: {
                                Label("网站规则", systemImage: "line.3.horizontal.decrease.circle")
                            }
                            .disabled(viewModel.websitePreferenceBusy)
                            Text("域名规则包含此域名及其子域名；仅在规则模式下参与分流。IP 地址规则只匹配该 IP。")
                                .font(.caption).foregroundColor(.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                            if let preference = viewModel.websitePreference(for: result.host) {
                                Text("已保存为总是\(preference.route == "proxy" ? "走代理" : "直连")。")
                                    .font(.caption).foregroundColor(.secondary)
                            }
                        }

                        WebsitePreferenceFeedbackView(viewModel: viewModel, host: result.host)

                        if result.connectionFailed && result.route == "proxy" && viewModel.websiteResultIsCurrent {
                            if !viewModel.websiteRecoveryGroups.isEmpty {
                                Menu {
                                    ForEach(viewModel.websiteRecoveryGroups) { group in
                                        Section(ProxyDisplay.name(group.name)) {
                                            ForEach(group.all.filter { $0 != group.now && $0 != "REJECT" && $0 != "DIRECT" }, id: \.self) { proxy in
                                                Button(ProxyDisplay.name(proxy)) { Task { await viewModel.changeNodeAndRecheck(group: group.name, proxy: proxy) } }
                                            }
                                        }
                                    }
                                } label: { Label("换个节点并重测", systemImage: "arrow.triangle.2.circlepath") }
                                .disabled(viewModel.isCheckingWebsite || viewModel.isRecoveringWebsite)
                                Text("会改变对应分组后续连接的节点。")
                                    .font(.caption).foregroundColor(.secondary)
                            } else {
                                Button("重新检测") { check() }
                                Text("这条路径由自动分组决定，可先测试节点延迟或在菜单中调整分组。")
                                    .font(.caption).foregroundColor(.secondary)
                            }
                        } else if result.connectionFailed && result.route == "direct" && viewModel.websiteResultIsCurrent && viewModel.currentMode != "global" {
                            Button("切到全局后重测") { confirmGlobal = true }
                                .disabled(viewModel.isCheckingWebsite || viewModel.isRecoveringWebsite)
                        } else if ["engineUnavailable", "proxyUnavailable"].contains(result.outcome) {
                            Button("启动引擎后重测") {
                                Task { await viewModel.startCore(); await viewModel.checkWebsite(address) }
                            }
                            .disabled(viewModel.isCheckingWebsite || viewModel.isRecoveringWebsite)
                            Text("启动引擎不等于开启系统代理；本次检测会主动经过本地代理端口。")
                                .font(.caption).foregroundColor(.secondary)
                        } else if result.outcome == "certificate" {
                            Text("请检查系统时间、网站证书或网络登录页；检测保留证书验证。")
                                .font(.callout).foregroundColor(.secondary)
                        } else if result.route == "unknown" {
                            Button("重新检测") { check() }.disabled(viewModel.isCheckingWebsite || viewModel.isRecoveringWebsite)
                            Text("短连接可能在采样前结束；没有捕获到证据时，不能据此判断直连或代理。")
                                .font(.caption).foregroundColor(.secondary)
                        }
                        DisclosureGroup("路径证据", isExpanded: $showingEvidence) {
                            VStack(alignment: .leading, spacing: 8) {
                                evidence("请求", "\(result.scheme.uppercased()) GET · \(result.host)")
                                evidence("命中规则", result.rule.isEmpty ? "未捕获" : "\(result.rule) \(result.rulePayload)")
                                evidence("节点链", result.chains.isEmpty ? "未捕获" : result.chains.reversed().map(ProxyDisplay.name).joined(separator: " → "))
                                evidence("HTTP", result.statusCode == 0 ? "未收到网页响应" : String(result.statusCode))
                            }.padding(.top, 8)
                        }
                    }
                    if !viewModel.websiteResultIsCurrent {
                        Text("网络或配置已变化，请重新检测。")
                            .font(.callout).foregroundColor(.orange)
                    }
                }
                if let previous = viewModel.websitePreviousMode {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("已切到全局，影响所有进入 ProxyCat 的新连接，直到你恢复或另选模式。")
                            .font(.callout)
                        Button("恢复\(previous == "direct" ? "直连" : "规则")模式") {
                            Task { await viewModel.restoreWebsiteMode() }
                        }
                        .disabled(viewModel.isCheckingWebsite || viewModel.isChangingMode)
                    }
                    .padding(12).background(Color.orange.opacity(0.1)).cornerRadius(8)
                }
                Divider()
                Text(webDAV ? "支持 HTTP、HTTPS 和 WebDAV 地址，可带端口。检测不会登录或修改文件。" : "网站检测使用本地代理端口，不携带浏览器登录状态，也不跟随跳转。结果只代表这次请求。")
                    .font(.caption).foregroundColor(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                if !viewModel.systemProxyEnabled && !viewModel.tunEnabled {
                    Text("当前系统代理和 TUN 都已关闭，只有主动使用本地代理的程序会进入 ProxyCat。")
                        .font(.caption).foregroundColor(.orange)
                }
            }
            .padding(24)
        }
        .frame(minWidth: 500, minHeight: 420)
        .alert("切到全局并检测？", isPresented: $confirmGlobal) {
            Button("取消", role: .cancel) {}
            Button("切换并检测") { Task { await viewModel.checkWebsiteUsingGlobal() } }
        } message: {
            Text("这会改变所有进入 ProxyCat 的新连接，已有连接可能继续原路径。检测后可点击“恢复原模式”；关闭此窗口不会自动恢复。")
        }
    }

    private func check() {
        guard !viewModel.isCheckingWebsite, !viewModel.isRecoveringWebsite else { return }
        if isWebDAVAddress { webDAV = true }
        Task { await viewModel.checkWebsite(address, webDAV: webDAV) }
    }
    private func checkTime(_ raw: String) -> String {
        guard let date = ISO8601DateFormatter().date(from: raw) else { return raw }
        let formatter = DateFormatter(); formatter.dateFormat = "HH:mm:ss"
        return formatter.string(from: date)
    }
    private func evidence(_ label: String, _ value: String) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Text(label).foregroundColor(.secondary).frame(width: 70, alignment: .leading)
            Text(value).textSelection(.enabled)
            Spacer(minLength: 0)
        }.font(.callout)
    }
}

struct WebsitePreferenceFeedbackView: View {
    @ObservedObject var viewModel: StatusViewModel
    let host: String

    var body: some View {
        if viewModel.websitePreferenceFeedbackHost == WebsitePreference.hostKey(host) {
            VStack(alignment: .leading, spacing: 4) {
                if viewModel.isSavingWebsitePreference {
                    HStack(spacing: 6) { ProgressView().controlSize(.small); Text("正在应用或验证网站偏好…") }
                }
                if let status = viewModel.websitePreferenceStatus {
                    Text(status).foregroundColor(status.contains("失败") || status.contains("尚未验证") ? .orange : .secondary)
                }
                if let result = viewModel.websitePreferenceVerification {
                    Text("本次路径：\(result.routeLabel) · \(result.reason)")
                    Text("命中：\(result.rule.isEmpty ? "未捕获" : result.rule) \(result.rulePayload)")
                    if !result.chains.isEmpty {
                        Text("节点链：\(result.chains.reversed().map(ProxyDisplay.name).joined(separator: " → "))")
                    }
                }
            }
            .font(.caption).fixedSize(horizontal: false, vertical: true)
        }
    }
}

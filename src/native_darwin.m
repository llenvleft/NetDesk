#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
@interface DeskDelegate : NSObject<NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate>
@property(strong) NSWindow *window;
@property(strong) NSStatusItem *item;
@property(strong) WKWebView *web;
@property(strong) NSURL *url;
@end
@implementation DeskDelegate
-(void)openDesk:(id)sender{ [NSApp activateIgnoringOtherApps:YES]; [self.window makeKeyAndOrderFront:nil]; }
-(BOOL)windowShouldClose:(id)sender{ [self.window orderOut:nil]; return NO; }
-(BOOL)applicationShouldHandleReopen:(NSApplication*)app hasVisibleWindows:(BOOL)flag{ [self openDesk:nil]; return YES; }
-(void)quitDesk:(id)sender{[NSApp stop:nil]; NSEvent *e=[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0];[NSApp postEvent:e atStart:NO];}
-(NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender{[self quitDesk:nil];return NSTerminateCancel;}
-(void)applicationDidFinishLaunching:(NSNotification*)note{
 NSRect screen=NSScreen.mainScreen.visibleFrame;
 self.window=[[NSWindow alloc] initWithContentRect:NSMakeRect(0,0,MIN(1350,screen.size.width-45),MIN(875,screen.size.height-62)) styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|NSWindowStyleMaskMiniaturizable|NSWindowStyleMaskResizable backing:NSBackingStoreBuffered defer:NO];
 self.window.title=@"NetDesk  ·  网络运维工具箱";self.window.minSize=NSMakeSize(640,420);self.window.delegate=self;
 [self.window center]; self.web=[[WKWebView alloc] initWithFrame:self.window.contentView.bounds];self.web.UIDelegate=self;self.web.navigationDelegate=self;self.window.contentView=self.web;
 [self.web loadRequest:[NSURLRequest requestWithURL:self.url]];
 self.item=[[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
 self.item.button.title=@"◈ ND";self.item.button.toolTip=@"NetDesk 网络运维工具箱";
 NSMenu *menu=[[NSMenu alloc]init];[menu addItemWithTitle:@"打开 NetDesk" action:@selector(openDesk:) keyEquivalent:@""].target=self;
 [menu addItem:[NSMenuItem separatorItem]];[menu addItemWithTitle:@"退出并停止监测" action:@selector(quitDesk:) keyEquivalent:@"q"].target=self;self.item.menu=menu;
 NSMenu *bar=[[NSMenu alloc]init];NSMenuItem *appItem=[bar addItemWithTitle:@"NetDesk" action:nil keyEquivalent:@""];appItem.submenu=[menu copy];
 NSMenu *edit=[[NSMenu alloc]initWithTitle:@"编辑"];[edit addItemWithTitle:@"全选" action:@selector(selectAll:) keyEquivalent:@"a"];[edit addItemWithTitle:@"剪切" action:@selector(cut:) keyEquivalent:@"x"];[edit addItemWithTitle:@"复制" action:@selector(copy:) keyEquivalent:@"c"];[edit addItemWithTitle:@"粘贴" action:@selector(paste:) keyEquivalent:@"v"];[edit addItemWithTitle:@"撤销" action:@selector(undo:) keyEquivalent:@"z"];[bar addItemWithTitle:@"编辑" action:nil keyEquivalent:@""].submenu=edit;NSApp.mainMenu=bar;
 [self openDesk:nil];
#ifdef DESK_CHECK
 dispatch_after(dispatch_time(DISPATCH_TIME_NOW,3*NSEC_PER_SEC),dispatch_get_main_queue(),^{
 [self.web takeSnapshotWithConfiguration:nil completionHandler:^(NSImage*img,NSError*err){
 NSBitmapImageRep *r=[NSBitmapImageRep imageRepWithData:img.TIFFRepresentation];
 [[r representationUsingType:NSBitmapImageFileTypePNG properties:@{}] writeToFile:NSProcessInfo.processInfo.environment[@"DESK_CHECK_PATH"] atomically:YES];
 [self.window performClose:nil]; NSLog(@"tray close hidden %d", !self.window.visible); [self openDesk:nil]; NSLog(@"tray reopened %d", self.window.visible); [self quitDesk:nil];
 }];
 });
#endif
}
-(void)webView:(WKWebView*)web decidePolicyForNavigationAction:(WKNavigationAction*)action decisionHandler:(void(^)(WKNavigationActionPolicy))done{
 NSURL *to=action.request.URL;done([to.host isEqual:self.url.host]&&[to.port isEqual:self.url.port]&&[to.scheme isEqual:@"http"] ? WKNavigationActionPolicyAllow:WKNavigationActionPolicyCancel);
}
-(void)webView:(WKWebView*)web runOpenPanelWithParameters:(WKOpenPanelParameters*)params initiatedByFrame:(WKFrameInfo*)frame completionHandler:(void(^)(NSArray<NSURL*>*))done{
 NSOpenPanel *p=[NSOpenPanel openPanel];p.allowsMultipleSelection=params.allowsMultipleSelection;[p beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse result){done(result==NSModalResponseOK?p.URLs:nil);}];
}
-(void)webView:(WKWebView*)web runJavaScriptConfirmPanelWithMessage:(NSString*)msg initiatedByFrame:(WKFrameInfo*)frame completionHandler:(void(^)(BOOL))done{ NSAlert*a=[NSAlert new];a.messageText=msg;[a addButtonWithTitle:@"确定"];[a addButtonWithTitle:@"取消"];done([a runModal]==NSAlertFirstButtonReturn);}
@end
static DeskDelegate *delegate;
void runWindow(const char *url){@autoreleasepool{[NSApplication sharedApplication];[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];delegate=[DeskDelegate new];delegate.url=[NSURL URLWithString:[NSString stringWithUTF8String:url]];NSApp.delegate=delegate;[NSApp run];}}
void showAlert(const char *text){@autoreleasepool{[NSApplication sharedApplication];NSAlert *a=[NSAlert new];a.messageText=@"NetDesk";a.informativeText=[NSString stringWithUTF8String:text];[a runModal];}}


static void stopSpeedWindow(void) {
    [NSApp stop:nil];
    [NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0] atStart:NO];
}

// A separate, transient browser with no NetDesk session or file picker.
@interface SpeedWindow : NSObject <WKScriptMessageHandler, WKNavigationDelegate, NSWindowDelegate>
@end
@implementation SpeedWindow
- (void)windowWillClose:(NSNotification *)notification { stopSpeedWindow(); }
- (void)webView:(WKWebView *)web decidePolicyForNavigationAction:(WKNavigationAction *)action decisionHandler:(void (^)(WKNavigationActionPolicy))done {
    NSURL *url = action.request.URL;
    BOOL allowed = [url.scheme isEqual:@"https"] && [url.host isEqual:@"test.ustc.edu.cn"] &&
                   (!url.port || url.port.intValue == 443) && (!action.targetFrame.isMainFrame || [url.path isEqual:@"/"]);
    done(allowed ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}
- (void)webView:(WKWebView *)web didFailProvisionalNavigation:(WKNavigation *)nav withError:(NSError *)error {
    if (error.code != NSURLErrorCancelled) { puts("[]"); fflush(stdout); stopSpeedWindow(); }
}
- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message {
    if (!message.frameInfo.isMainFrame || ![message.frameInfo.securityOrigin.host isEqual:@"test.ustc.edu.cn"] ||
        ![message.body isKindOfClass:NSString.class] || [message.body length] > 512) return;
    puts([message.body UTF8String]);
    fflush(stdout);
    if (![message.body hasPrefix:@"~"]) stopSpeedWindow();
}
@end

void ustcWindow(const char *url, const char *observer, int live) {
  @autoreleasepool {
    [NSApplication sharedApplication];
    [NSApp setActivationPolicy:live ? NSApplicationActivationPolicyAccessory : NSApplicationActivationPolicyRegular];
    SpeedWindow *delegate = [SpeedWindow new];
    WKWebViewConfiguration *config = [WKWebViewConfiguration new];
#if __MAC_OS_X_VERSION_MAX_ALLOWED >= 140000
    if (@available(macOS 14.0, *)) {
        if (live) config.preferences.inactiveSchedulingPolicy = WKInactiveSchedulingPolicyNone;
    }
#endif
    config.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
    [config.userContentController addScriptMessageHandler:delegate name:@"ustc"];
    [config.userContentController addUserScript:[[WKUserScript alloc] initWithSource:[NSString stringWithUTF8String:observer] injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:YES]];
    NSRect screen = NSScreen.mainScreen.visibleFrame;
    NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0,0,MIN(1000,screen.size.width-45),MIN(760,screen.size.height-65))
        styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|NSWindowStyleMaskResizable backing:NSBackingStoreBuffered defer:NO];
    window.releasedWhenClosed = NO;
    window.title = @"NetDesk  ·  中国科学技术大学测速网站  ·  test.ustc.edu.cn";
    window.delegate = delegate;
    WKWebView *web = [[WKWebView alloc] initWithFrame:window.contentView.bounds configuration:config];
    window.contentView = web;
    web.navigationDelegate = delegate;
    [window center];
    if (!live) { [window makeKeyAndOrderFront:nil]; [NSApp activateIgnoringOtherApps:YES]; }
    [web loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:[NSString stringWithUTF8String:url]]]];
    [NSApp run];
    [web stopLoading];
    [window orderOut:nil];
  }
}

#import <CoreWLAN/CoreWLAN.h>
#import <CoreLocation/CoreLocation.h>
static CLLocationManager *wifiAccess;
static NSString *deskBand(CWChannel *c){
    if (!c) return @"—";
    switch (c.channelBand){
        case kCWChannelBand2GHz: return @"2.4 GHz";
        case kCWChannelBand5GHz: return @"5 GHz";
        default: return c.channelBand==3 ? @"6 GHz" : @"—";
    }
}
char *deskWiFi(void){
    @autoreleasepool{
        if (delegate) {
            dispatch_async(dispatch_get_main_queue(), ^{
                if (!wifiAccess) wifiAccess=[CLLocationManager new];
                if (wifiAccess.authorizationStatus==kCLAuthorizationStatusNotDetermined)
                    [wifiAccess requestWhenInUseAuthorization];
            });
        }
        CWInterface *w=[[CWWiFiClient sharedWiFiClient] interface];
        NSMutableArray *rows=[NSMutableArray array];
        NSMutableDictionary *d=[@{@"Rows":rows,@"Note":@"请检查无线网卡和系统定位授权。"} mutableCopy];
        if (w && w.powerOn){
            NSError *err=nil;
            NSSet *found=[w scanForNetworksWithName:nil error:&err];
            d[@"Current"]=[NSString stringWithFormat:@"%@   %@   %@   信道 %ld   %ld dBm   %.0f Mbps", w.interfaceName, w.ssid?:@"未连接或名称受限",deskBand(w.wlanChannel),(long)w.wlanChannel.channelNumber,(long)w.rssiValue,w.transmitRate];
            for (CWNetwork *n in found){
                [rows addObject:@[n.ssid?:@"隐藏或受限",n.bssid?:@"—",deskBand(n.wlanChannel),@(n.wlanChannel.channelNumber),@(n.rssiValue),@(n.noiseMeasurement)]];
            }
            d[@"Note"]=err.localizedDescription?:@"信号和噪声单位为 dBm，名称或地址缺失时请检查定位权限，授权后重新分析。";
        }
        NSData *json=[NSJSONSerialization dataWithJSONObject:d options:0 error:nil];
        return strdup([[[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding] UTF8String]);
    }
}

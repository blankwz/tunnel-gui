#import <Cocoa/Cocoa.h>

extern void goMacTrayOnShow(void);
extern void goMacTrayOnCopyURL(void);
extern void goMacTrayOnQuit(void);

@interface TunnelGUITrayHandler : NSObject
- (void)onShow:(id)sender;
- (void)onCopyURL:(id)sender;
- (void)onQuit:(id)sender;
@end

@implementation TunnelGUITrayHandler
- (void)onShow:(id)sender {
    goMacTrayOnShow();
}
- (void)onCopyURL:(id)sender {
    goMacTrayOnCopyURL();
}
- (void)onQuit:(id)sender {
    goMacTrayOnQuit();
}
@end

static NSStatusItem *gStatusItem = nil;
static TunnelGUITrayHandler *gTrayHandler = nil;

void macTrayInit(const void *pngBytes, int pngLen) {
    NSData *iconData = nil;
    if (pngBytes != NULL && pngLen > 0) {
        iconData = [NSData dataWithBytes:pngBytes length:(NSUInteger)pngLen];
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gStatusItem != nil) {
            return;
        }
        gTrayHandler = [[TunnelGUITrayHandler alloc] init];
        gStatusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
        [gStatusItem retain];

        if (gStatusItem.button != nil) {
            gStatusItem.button.toolTip = @"Tunnel GUI";
            if (iconData != nil) {
                NSImage *img = [[[NSImage alloc] initWithData:iconData] autorelease];
                if (img != nil) {
                    [img setSize:NSMakeSize(18, 18)];
                    gStatusItem.button.image = img;
                } else {
                    gStatusItem.button.title = @"TG";
                }
            } else {
                gStatusItem.button.title = @"TG";
            }
        }

        NSMenu *menu = [[[NSMenu alloc] initWithTitle:@"Tunnel GUI"] autorelease];

        NSMenuItem *showItem = [[[NSMenuItem alloc] initWithTitle:@"显示主窗口"
                                                           action:@selector(onShow:)
                                                    keyEquivalent:@""] autorelease];
        showItem.target = gTrayHandler;
        [menu addItem:showItem];

        NSMenuItem *copyItem = [[[NSMenuItem alloc] initWithTitle:@"复制公网 URL"
                                                           action:@selector(onCopyURL:)
                                                    keyEquivalent:@""] autorelease];
        copyItem.target = gTrayHandler;
        [menu addItem:copyItem];

        [menu addItem:[NSMenuItem separatorItem]];

        NSMenuItem *quitItem = [[[NSMenuItem alloc] initWithTitle:@"退出 Tunnel GUI"
                                                           action:@selector(onQuit:)
                                                    keyEquivalent:@""] autorelease];
        quitItem.target = gTrayHandler;
        [menu addItem:quitItem];

        gStatusItem.menu = menu;
    });
}

void macTrayDestroy(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gStatusItem != nil) {
            [[NSStatusBar systemStatusBar] removeStatusItem:gStatusItem];
            [gStatusItem release];
            gStatusItem = nil;
        }
        if (gTrayHandler != nil) {
            [gTrayHandler release];
            gTrayHandler = nil;
        }
    });
}
